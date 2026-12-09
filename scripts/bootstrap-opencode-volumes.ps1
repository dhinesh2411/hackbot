<#
.SYNOPSIS
  Seed/resync the hackbot opencode named volumes from the host WSL distro.
  Thin PowerShell wrapper around scripts/bootstrap-opencode-volumes.sh
  (the real work runs inside WSL so tar streams stay binary-safe).

.EXAMPLE
  .\scripts\bootstrap-opencode-volumes.ps1
  .\scripts\bootstrap-opencode-volumes.ps1 -Force
#>
param(
    [switch]$Force,
    [string]$Distro = "kali-linux",
    [string]$RepoWslPath = "/tmp/opencode/hackbot"
)
$ErrorActionPreference = "Stop"
$argsList = @($RepoWslPath + "/scripts/bootstrap-opencode-volumes.sh")
if ($Force) { $argsList += "--force" }
wsl -d $Distro -- bash @argsList
exit $LASTEXITCODE
