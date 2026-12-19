$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
. "$PSScriptRoot/publisher.ps1"
$work = New-Item -ItemType Directory -Path (Join-Path $env:RUNNER_TEMP ([guid]::NewGuid().ToString()))
$tool = Build-IdentityReader $work
$expected = 'Aheadscale.VpnPrototype_9kyyx27wet2q6'
$oldSid = 'S-1-15-2-105624533-398837595-3937488834-2670283292-4040557573-1898541279-994783815'
$old = Read-Identity $tool 'CN=Aheadscale VPN Prototype' $work
if ($old.family -cne $expected -or $old.sid -cne $oldSid) { throw 'SDK identity mismatch' }
$fixture = 'CN=Example & Co, O=Example, C=US'
$other = Read-Identity $tool $fixture $work
if ($other.family -eq $expected -or $other.sid -eq $oldSid) { throw 'Publisher binding was lost' }
$stage = Join-Path $work 'inputs'
Write-PublisherInputs $other $stage ('1' * 64)
$files = @(Get-ChildItem $stage -File -Recurse)
if ($files.Count -ne 6) { throw 'Unexpected release input set' }
foreach ($file in $files) {
    $text = Get-Content $file.FullName -Raw
    if ($text -match '9kyyx27wet2q6|105624533|CN=Aheadscale VPN Prototype|TrustedPeople|Import-Certificate|New-SelfSignedCertificate|-test\.ps1') { throw $file.Name }
    if ($file.Name -notin @('Package.appxmanifest','pipe_spike.cpp') -and !$text.Contains($other.family)) { throw "Missing family in $file" }
    if ($file.Extension -eq '.appxmanifest' -and ([xml]$text).Package.Identity.Publisher -cne $fixture) { throw 'XML escaping' }
    if ($file.Extension -eq '.h' -and !$text.Contains($other.sid)) { throw 'Missing SID' }
}
# Create a disposable, untrusted public certificate in memory only.
$rsa = [Security.Cryptography.RSA]::Create(2048)
$request = [Security.Cryptography.X509Certificates.CertificateRequest]::new('CN=Fixture',$rsa,'SHA256',[Security.Cryptography.RSASignaturePadding]::Pkcs1)
$cert = $request.CreateSelfSigned([DateTimeOffset]::UtcNow.AddDays(-1),[DateTimeOffset]::UtcNow.AddDays(1))
$path = Join-Path $work 'fixture.cer'
[IO.File]::WriteAllBytes($path, $cert.RawData)
$cert.Dispose()
$rsa.Dispose()
foreach ($pin in @(('0' * 64), (Get-FileHash $path).Hash)) {
    $rejected = $false
    try { & "$PSScriptRoot/prepare.ps1" -Certificate $path -Sha256 $pin -OutputDirectory "$work/rejected" }
    catch { if ($_.Exception.Message -notmatch 'pin mismatch|self-signed') { throw }; $rejected = $true }
    if (!$rejected -or (Test-Path "$work/rejected")) { throw 'Unexpected publishing inputs' }
}
'Publisher binding, isolated inputs and certificate refusals passed' >> $env:GITHUB_STEP_SUMMARY
