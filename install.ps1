#Requires -Version 5.1
<#
.SYNOPSIS
    Install claude-context-monitor and claude-statusline for Claude Code on Windows.
.DESCRIPTION
    Downloads the latest release, installs binaries, and configures Claude Code settings.
.PARAMETER InstallDir
    Directory to install binaries into. Defaults to ~\bin.
#>
param(
    [string]$InstallDir = "$env:USERPROFILE\bin"
)

$ErrorActionPreference = 'Stop'
$Repo = 'stigsb/claude-context-monitor'
$SettingsFile = "$env:USERPROFILE\.claude\settings.json"

# Detect architecture
$Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
    'X64'   { 'amd64' }
    'Arm64' { 'arm64' }
    default { Write-Error "Unsupported architecture: $_"; exit 1 }
}

Write-Host "Installing claude-context-monitor for windows/${Arch}..."

# Get latest release tag
$Release = Invoke-RestMethod -Uri "https://api.github.com/repos/${Repo}/releases/latest"
$Tag = $Release.tag_name
$Version = $Tag -replace '^v', ''
Write-Host "Latest release: ${Tag}"

# Download and extract
$ZipName = "claude-context-monitor_${Version}_windows_${Arch}.zip"
$Url = "https://github.com/${Repo}/releases/download/${Tag}/${ZipName}"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ([System.IO.Path]::GetRandomFileName())
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    $ZipPath = Join-Path $TmpDir $ZipName
    Write-Host "Downloading ${Url}..."
    Invoke-WebRequest -Uri $Url -OutFile $ZipPath -UseBasicParsing
    Expand-Archive -Path $ZipPath -DestinationPath $TmpDir -Force

    # Install binaries
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    foreach ($Bin in @('claude-context-monitor.exe', 'claude-statusline.exe')) {
        $Src = Join-Path $TmpDir $Bin
        if (Test-Path $Src) {
            Copy-Item -Path $Src -Destination (Join-Path $InstallDir $Bin) -Force
            Write-Host "Installed $(Join-Path $InstallDir $Bin)"
        }
    }
} finally {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}

# Migration: remove obsolete gsd-* binaries from prior installs
foreach ($OldBin in @('gsd-context-monitor.exe', 'gsd-statusline.exe')) {
    $OldPath = Join-Path $InstallDir $OldBin
    if (Test-Path $OldPath) {
        Remove-Item -Path $OldPath -Force
        Write-Host "Removed obsolete binary $OldPath"
    }
}

# Add to PATH if not already there
$UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if ($UserPath -notlike "*$InstallDir*") {
    [Environment]::SetEnvironmentVariable('Path', "$InstallDir;$UserPath", 'User')
    $env:Path = "$InstallDir;$env:Path"
    Write-Host "Added $InstallDir to user PATH"
}

# Configure Claude Code settings
$MonitorPath = (Join-Path $InstallDir 'claude-context-monitor.exe') -replace '\\', '/'
$StatuslinePath = (Join-Path $InstallDir 'claude-statusline.exe') -replace '\\', '/'

$SettingsDir = Split-Path $SettingsFile -Parent
if (-not (Test-Path $SettingsDir)) {
    New-Item -ItemType Directory -Path $SettingsDir -Force | Out-Null
}

if (Test-Path $SettingsFile) {
    $Settings = Get-Content $SettingsFile -Raw | ConvertFrom-Json
} else {
    $Settings = [PSCustomObject]@{}
}

# Ensure hooks.PostToolUse exists
if (-not $Settings.PSObject.Properties['hooks']) {
    $Settings | Add-Member -NotePropertyName 'hooks' -NotePropertyValue ([PSCustomObject]@{})
}
if (-not $Settings.hooks.PSObject.Properties['PostToolUse']) {
    $Settings.hooks | Add-Member -NotePropertyName 'PostToolUse' -NotePropertyValue @()
}

# Check if hook already exists (matches both new claude-* and legacy gsd-* names)
$Existing = $false
$Migrated = $false
foreach ($Entry in $Settings.hooks.PostToolUse) {
    foreach ($H in $Entry.hooks) {
        if ($H.command -like '*claude-context-monitor*' -or $H.command -like '*gsd-context-monitor*') {
            if ($H.command -like '*gsd-context-monitor*') { $Migrated = $true }
            $H.command = $MonitorPath
            $Existing = $true
        }
    }
}

if (-not $Existing) {
    $NewHook = [PSCustomObject]@{
        hooks = @(
            [PSCustomObject]@{
                type    = 'command'
                command = $MonitorPath
            }
        )
    }
    $Settings.hooks.PostToolUse += $NewHook
    Write-Host "Added PostToolUse hook: $MonitorPath"
} elseif ($Migrated) {
    Write-Host "Migrated PostToolUse hook from gsd-context-monitor to $MonitorPath"
} else {
    Write-Host "PostToolUse hook already configured, updated path to $MonitorPath"
}

# Set statusLine (detect migration from gsd-statusline)
$PrevStatusline = ''
if ($Settings.PSObject.Properties['statusLine'] -and $Settings.statusLine.PSObject.Properties['command']) {
    $PrevStatusline = [string]$Settings.statusLine.command
}
if ($Settings.PSObject.Properties['statusLine']) {
    $Settings.statusLine = [PSCustomObject]@{ type = 'command'; command = $StatuslinePath }
} else {
    $Settings | Add-Member -NotePropertyName 'statusLine' -NotePropertyValue ([PSCustomObject]@{
        type    = 'command'
        command = $StatuslinePath
    })
}
if ($PrevStatusline -like '*gsd-statusline*') {
    Write-Host "Migrated statusLine from gsd-statusline to $StatuslinePath"
} else {
    Write-Host "Set statusLine: $StatuslinePath"
}

$Settings | ConvertTo-Json -Depth 10 | Set-Content $SettingsFile -Encoding UTF8
Write-Host ""
Write-Host "Done! Restart Claude Code to activate."
