function Build-IdentityReader($Work) {
    $build = Join-Path $Work 'sdk'
    & cmake -S $PSScriptRoot -B $build -G 'Visual Studio 17 2022' -A x64 | Out-Host
    if ($LASTEXITCODE) { throw 'Identity reader configure failed' }
    & cmake --build $build --config Release | Out-Host
    if ($LASTEXITCODE) { throw 'Identity reader build failed' }
    return Join-Path $build 'Release/identity.exe'
}

function Read-Identity($Tool, [string]$Publisher, $Work) {
    $manifest = [xml](Get-Content "$PSScriptRoot/../Package.appxmanifest" -Raw)
    $manifest.Package.Identity.Publisher = $Publisher
    $template = $manifest.OuterXml
    $path = Join-Path $Work 'AppxManifest.xml'
    # Version and processor architecture do not enter the package family name.
    [IO.File]::WriteAllText($path, $template.Replace('@VERSION@','1.0.0.0').Replace('@ARCHITECTURE@','x64'))
    $parts = @(& $Tool $path)
    if ($LASTEXITCODE -or $parts.Count -ne 2 -or
        $parts[0] -cnotmatch '^Aheadscale\.VpnPrototype_[0-9a-z]{13}$' -or
        $parts[1] -cnotmatch '^S-1-15-2(-[0-9]+){7}$') { throw 'Invalid Windows package identity' }
    return [pscustomobject]@{ publisher=$Publisher; family=$parts[0]; sid=$parts[1]; manifest=$template }
}

function Replace-Once([string]$Source, [string]$Old, [string]$New) {
    $index = $Source.IndexOf($Old, [StringComparison]::Ordinal)
    if ($index -lt 0 -or $Source.LastIndexOf($Old, [StringComparison]::Ordinal) -ne $index) {
        throw "Unexpected source template for $Old"
    }
    return $Source.Replace($Old, $New)
}

function Write-PublisherInputs($Identity, $Destination, [string]$Pin) {
    if ($Pin -notmatch '^[0-9a-fA-F]{64}$') { throw 'Missing certificate pin' }
    $repo = (Resolve-Path "$PSScriptRoot/../../..").Path
    $vpn = 'packaging/windows-vpn-prototype'
    $old = 'Aheadscale.VpnPrototype_9kyyx27wet2q6'
    $oldSid = 'S-1-15-2-105624533-398837595-3937488834-2670283292-4040557573-1898541279-994783815'
    $files = @{}
    foreach ($path in @('client/internal/windowsvpn/session_windows.go',"$vpn/src/ipc_probe.h","$vpn/src/session_controller.cpp")) {
        $source = Get-Content -LiteralPath (Join-Path $repo $path) -Raw
        $files[$path] = Replace-Once $source $old $Identity.family
    }
    # Encode every UTF-16 code unit. The certificate subject must never become C++ syntax.
    $literal = -join ($Identity.publisher.ToCharArray() | ForEach-Object { '\x{0:x4}' -f [int]$_ })
    $header = "$vpn/src/ipc_probe.h"
    $files[$header] = Replace-Once $files[$header] $oldSid $Identity.sid
    $files[$header] = Replace-Once $files[$header] 'CN=Aheadscale VPN Prototype' $literal
    # Public inputs exclude the separate preview probe package as an IPC caller.
    $pipe = "$vpn/src/pipe_spike.cpp"
    $files[$pipe] = Replace-Once (Get-Content (Join-Path $repo $pipe) -Raw) '&&family!=L"Aheadscale.VpnNegativeProbe_9kyyx27wet2q6"' ''
    $files["$vpn/Package.appxmanifest"] = $Identity.manifest
    $check = Get-Content "$PSScriptRoot/verify.ps1.in" -Raw
    $files["$vpn/scripts/verify-publisher.ps1"] = $check.Replace('@FAMILY@',$Identity.family).Replace('@PIN@',$Pin)
    $dest = New-Item -ItemType Directory -Path $Destination -ErrorAction Stop
    foreach ($entry in $files.GetEnumerator()) {
        $path = Join-Path $dest.FullName $entry.Key
        $null = [IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($path))
        [IO.File]::WriteAllText($path, $entry.Value)
    }
}
