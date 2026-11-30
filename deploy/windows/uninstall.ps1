# The Stem - Windows removal script
# Run as Administrator from an extracted Stem Windows archive.
#
# Takes Stem's certificate out of the trust store, then removes the Stem
# service. stem.exe in Program Files and everything under %ProgramData%\stem
# stay, as with `stem service uninstall`.
#
# Keep this file ASCII: Windows PowerShell 5.1 reads a BOM-less script as the
# ANSI code page and mangles anything else.

$ErrorActionPreference = "Stop"

$InstalledBinary = Join-Path (Join-Path $env:ProgramFiles "Stem") "stem.exe"

$Principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $Principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Error "Stem removal requires an elevated PowerShell session. Reopen PowerShell as Administrator and run uninstall.ps1 again."
    exit 1
}

if (-not (Test-Path $InstalledBinary)) {
    Write-Error "Cannot find $InstalledBinary. Stem is not installed."
    exit 1
}

# Nothing trusted is not an error worth stopping for, but whatever it says is
# shown.
& $InstalledBinary install-ca --uninstall
if ($LASTEXITCODE -ne 0) {
    Write-Warning "Could not remove Stem's certificate from the trust store (see above). If it was trusted, run: stem install-ca --uninstall"
}

& $InstalledBinary service uninstall
if ($LASTEXITCODE -ne 0) {
    $ExitCode = $LASTEXITCODE
    Write-Error "Removing the Stem service failed with exit code $ExitCode."
    exit $ExitCode
}
