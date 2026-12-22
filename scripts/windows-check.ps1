# Installs SubPas, uses the command line and the window on the test clip, and
# removes it again. It runs on a CI computer: it sends key presses to the window.
param([string]$Dist, [string]$Screenshots)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$root = Split-Path $PSScriptRoot
New-Item -ItemType Directory -Force $Screenshots | Out-Null
$Screenshots = (Resolve-Path $Screenshots).Path

function Save-Screen($name) {
  $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $image = New-Object System.Drawing.Bitmap $b.Width, $b.Height
  [System.Drawing.Graphics]::FromImage($image).CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
  $image.Save("$Screenshots\$name.png")
}

function Wait-For($what, $seconds, [scriptblock]$test) {
  for ($i = 0; $i -lt $seconds * 2; $i++) {
    if (& $test) { return }
    Start-Sleep -Milliseconds 500
  }
  Save-Screen 'failed'
  throw "Timeout: $what"
}

# Returns the start of the first line in seconds.
function Get-FirstTime($path) {
  $line = Get-Content -LiteralPath $path -Encoding utf8 | Select-Object -Skip 1 -First 1
  [TimeSpan]::ParseExact($line.Substring(0, 12), 'hh\:mm\:ss\,fff', $null).TotalSeconds
}

function Test-Subtitle($path, $want) {
  $got = Get-FirstTime $path
  Write-Host ('first line at {0:n2} s, correct is {1:n2} s' -f $got, $want)
  if ([Math]::Abs($got - $want) -gt 0.3) { throw 'The time is wrong' }
}

Write-Host 'Install without questions'
$setup = (Get-Item "$Dist\*windows-setup.exe").FullName
$p = Start-Process $setup -ArgumentList '/S' -Wait -PassThru
if ($p.ExitCode -ne 0) { throw "The installer failed: $($p.ExitCode)" }
$app = "$env:LOCALAPPDATA\Programs\SubPas"
foreach ($f in 'SubPas.exe', 'ffmpeg.exe', 'ffprobe.exe', 'uninstall.exe') {
  if (-not (Test-Path "$app\$f")) { throw "$f is not installed" }
}
if (-not (Test-Path "$([Environment]::GetFolderPath('Desktop'))\SubPas.lnk")) { throw 'No desktop shortcut' }

# The command line and the window get their own folder with a space and an accent.
function New-MovieFolder($name) {
  $dir = Join-Path $env:RUNNER_TEMP $name
  New-Item -ItemType Directory $dir | Out-Null
  Copy-Item "$root\internal\job\testdata\clip.mkv" "$dir\My Movie (1940).mkv"
  $n = 0
  $text = foreach ($line in Get-Content "$root\internal\align\testdata\friday.en.times") {
    $a, $b = $line.Split(' ') | ForEach-Object { [int]$_ - 600000 }
    if ($a -lt 1000 -or $b -gt 420000) { continue }
    $n++
    $from, $to = $a, $b | ForEach-Object { [TimeSpan]::FromMilliseconds($_ + 12500).ToString('hh\:mm\:ss\,fff') }
    "$n`r`n$from --> $to`r`nBaris $n`r`n"
  }
  $text | Set-Content "$dir\download.srt" -Encoding utf8
  $dir
}

Write-Host 'Command line'
$dir = New-MovieFolder "Film Saya $([char]0xe9) 1"
$right = (Get-FirstTime "$dir\download.srt") - 12.5
$p = Start-Process "$app\SubPas.exe" -ArgumentList 'match', '-mkv', "`"$dir\My Movie (1940).mkv`"", "`"$dir\download.srt`"" `
  -Wait -PassThru -RedirectStandardOutput "$dir\out.json" -RedirectStandardError "$dir\err.txt"
Get-Content "$dir\out.json", "$dir\err.txt"
if ($p.ExitCode -ne 0) { throw "Exit code $($p.ExitCode)" }
Test-Subtitle "$dir\My Movie (1940).srt" $right
if (-not (Test-Path "$dir\My Movie (1940).subtitled.mkv")) { throw 'No MKV' }

Write-Host 'Window, with the keyboard only'
$dir = New-MovieFolder "Film Saya $([char]0xe9) 2"
$srt = "$dir\My Movie (1940).srt"
$p = Start-Process "$app\SubPas.exe" -ArgumentList "`"$dir\My Movie (1940).mkv`"", "`"$dir\download.srt`"" -PassThru
Wait-For 'the window' 60 { $p.Refresh(); $p.MainWindowHandle -ne 0 }
Start-Sleep 8
Save-Screen '1-ready'
$shell = New-Object -ComObject WScript.Shell
[void]$shell.AppActivate($p.Id)
Start-Sleep 1
[System.Windows.Forms.SendKeys]::SendWait('{ENTER}')
Wait-For 'the saved subtitle' 90 { Test-Path $srt }
Start-Sleep 2
Save-Screen '2-done'
Test-Subtitle $srt $right

# The focus is on "Play". Four times Tab goes to "Later".
[System.Windows.Forms.SendKeys]::SendWait('{TAB}{TAB}{TAB}{TAB}')
1..5 | ForEach-Object { [System.Windows.Forms.SendKeys]::SendWait(' '); Start-Sleep -Milliseconds 400 }
Start-Sleep 1
Save-Screen '3-later'
Test-Subtitle $srt ($right + 0.5)
if (Test-Path "$srt.bak") { throw 'A new shift must not make a backup' }

[System.Windows.Forms.SendKeys]::SendWait('{TAB}{ENTER}')
Wait-For 'the combined MKV' 60 { Test-Path "$dir\My Movie (1940).subtitled.mkv" }
Start-Sleep 2
Save-Screen '4-mkv'
Stop-Process $p

Write-Host 'Remove the app'
Start-Sleep 2
Start-Process "$app\uninstall.exe" -ArgumentList '/S' -Wait
Wait-For 'the uninstaller' 30 { -not (Test-Path "$app\SubPas.exe") }
Write-Host 'Everything works.'
