# Windows PowerShell 7. A separately approved fingerprint must come from the owner.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Certificate,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$Sha256,
    [Parameter(Mandatory)][string]$OutputDirectory
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
. "$PSScriptRoot/publisher.ps1"
$raw = [IO.File]::ReadAllBytes((Resolve-Path -LiteralPath $Certificate).Path)
if ([Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($raw)) -ne $Sha256) {
    throw 'Publisher certificate pin mismatch'
}
if ([Security.Cryptography.X509Certificates.X509Certificate2]::GetCertContentType($raw) -ne 'Cert') {
    throw 'Expected a public DER certificate'
}
$cert = [Security.Cryptography.X509Certificates.X509Certificate2]::new($raw)
$chain = [Security.Cryptography.X509Certificates.X509Chain]::new()
try {
    if ($cert.HasPrivateKey -or $cert.Issuer -eq $cert.Subject -or $cert.Subject -eq 'CN=Aheadscale VPN Prototype') {
        throw 'Private, prototype or self-signed certificate'
    }
    $codeSigning = '1.3.6.1.5.5.7.3.3'
    $eku = $cert.Extensions['2.5.29.37']
    if (!$eku -or $codeSigning -notin $eku.EnhancedKeyUsages.Value) { throw 'Code signing EKU required' }
    $chain.ChainPolicy.RevocationMode = 'Online'
    $null = $chain.ChainPolicy.ApplicationPolicy.Add([Security.Cryptography.Oid]::new($codeSigning))
    if (!$chain.Build($cert)) { throw 'Windows rejected publisher chain, validity or revocation status' }
    $subject = $cert.Subject
} finally {
    $cert.Dispose()
    $chain.Dispose()
}
$work = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))
try {
    $tool = Build-IdentityReader $work
    $identity = Read-Identity $tool $subject $work
    if ($identity.family -eq 'Aheadscale.VpnPrototype_9kyyx27wet2q6') { throw 'Prototype identity rejected' }
    Write-PublisherInputs $identity $OutputDirectory $Sha256
    $identity | Select-Object publisher, family, sid
} finally {
    Remove-Item -LiteralPath $work.FullName -Recurse -Force
}
