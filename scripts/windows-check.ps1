# Installs SubPas, uses the command line and the window on the test clip, updates
# an old version, and removes the app again. It runs on a CI computer: it sends
# key presses to the window. Old is an app with testVersion 0.0.1 and testReleases
# http://127.0.0.1:8123.
param([string]$Dist, [string]$Old, [string]$Screenshots)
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
if (-not (Select-String -LiteralPath $setup -Pattern 'level="asInvoker"' -Quiet)) { throw 'The installer asks for administrator rights' }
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

Write-Host 'List of the subtitles in a ZIP file, with the keyboard only'
$dir = New-MovieFolder 'Film Saya 3'
$srt = "$dir\My Movie (1940).srt"
Move-Item "$dir\download.srt" "$dir\My.Movie.1940.1080p.BluRay.srt"
"1`r`n00:00:01,000 --> 00:00:02,000`r`nFilm lain`r`n" | Set-Content "$dir\Another.Film.2001.srt" -Encoding utf8
Compress-Archive "$dir\*.srt" "$dir\download.zip"
Remove-Item "$dir\*.srt"
$p = Start-Process "$app\SubPas.exe" -ArgumentList "`"$dir\My Movie (1940).mkv`"", "`"$dir\download.zip`"" -PassThru
Wait-For 'the window with the list' 60 { $p.Refresh(); $p.MainWindowHandle -ne 0 }
Start-Sleep 6
[void]$shell.AppActivate($p.Id)
Start-Sleep 1
# Two languages, "Change", "Choose file" and "Search online" are before the list.
[System.Windows.Forms.SendKeys]::SendWait('{TAB}{TAB}{TAB}{TAB}{TAB}{TAB}')
Start-Sleep 1
Save-Screen '5-zip'
[System.Windows.Forms.SendKeys]::SendWait('{ENTER}')
Wait-For 'the subtitle from the ZIP file' 90 { Test-Path $srt }
Start-Sleep 1
Test-Subtitle $srt $right
Stop-Process $p

# One line is too short to compare. The picture must show a clear message.
"1`r`n00:00:01,000 --> 00:00:02,000`r`nFilm lain`r`n" | Set-Content "$dir\one.srt" -Encoding utf8
$p = Start-Process "$app\SubPas.exe" -ArgumentList "`"$dir\My Movie (1940).mkv`"", "`"$dir\one.srt`"" -PassThru
Start-Sleep 8
[void]$shell.AppActivate($p.Id)
Start-Sleep 1
[System.Windows.Forms.SendKeys]::SendWait('{ENTER}')
Start-Sleep 6
Save-Screen '5b-error'
Stop-Process $p

# This part uses public services, so it only makes a picture.
Copy-Item "$dir\My Movie (1940).mkv" "$dir\Charade.1963.1080p.BluRay.mkv"
$p = Start-Process "$app\SubPas.exe" -ArgumentList "`"$dir\Charade.1963.1080p.BluRay.mkv`"" -PassThru
Start-Sleep 15
Save-Screen '6-online'
Stop-Process $p

# A release server on this computer has the new installer.
$name = Split-Path -Leaf $setup
$version = $name.Split('-')[1]
$web = Join-Path $env:RUNNER_TEMP 'releases'
New-Item -ItemType Directory "$web\latest\download", "$web\download\v$version" | Out-Null
Copy-Item $setup "$web\download\v$version"
$sum = (Get-FileHash $setup).Hash.ToLower()
"$sum  $name" | Set-Content "$web\latest\download\SHA256SUMS.txt"
$server = Start-Process python -ArgumentList '-m', 'http.server', '8123', '--bind', '127.0.0.1', '--directory', "`"$web`"" -PassThru -WindowStyle Hidden
$new = "$env:RUNNER_TEMP\new.exe"
Copy-Item "$app\SubPas.exe" $new
$newHash = (Get-FileHash $new).Hash
$shortcut = "$([Environment]::GetFolderPath('Desktop'))\SubPas.lnk"
$cache = "$env:LOCALAPPDATA\SubPas\update"

function Start-OldApp {
  Start-Sleep 2
  Copy-Item $Old "$app\SubPas.exe" -Force
  if (Test-Path $cache) { Remove-Item -Recurse $cache }
  $p = Start-Process "$app\SubPas.exe" -PassThru
  Wait-For 'the download of the update' 90 { (Test-Path "$cache\$name") -and (Get-FileHash "$cache\$name" -ErrorAction SilentlyContinue).Hash -eq $sum }
  Start-Sleep 4
  $p.Refresh()
  $p
}
function Test-NewApp { (Get-FileHash "$app\SubPas.exe" -ErrorAction SilentlyContinue).Hash -eq $newHash }

Write-Host 'Update after the window closes'
Remove-Item $shortcut
$p = Start-OldApp
Save-Screen '7-update'
if (Test-NewApp) { throw 'The old app did not start' }
[void]$p.CloseMainWindow()
Wait-For 'the update after closing' 60 { Test-NewApp }
Wait-For 'the end of the installer' 30 { -not (Get-Process | Where-Object Path -eq "$cache\$name") }
if (Test-Path $shortcut) { throw 'The update made a new desktop shortcut' }
if (Get-Process SubPas -ErrorAction SilentlyContinue) { throw 'The app must stay closed' }

Write-Host 'Update with the button, which is the first one in the window'
$p = Start-OldApp
[void]$shell.AppActivate($p.Id)
Start-Sleep 1
[System.Windows.Forms.SendKeys]::SendWait('{TAB}{ENTER}')
Wait-For 'the update with the button' 60 { Test-NewApp }
Wait-For 'the new window' 60 { Get-Process SubPas -ErrorAction SilentlyContinue | Where-Object { $_.Id -ne $p.Id -and $_.MainWindowHandle -ne 0 } }
Add-Type -Namespace Native -Name User32 -MemberDefinition @'
[DllImport("user32.dll")] public static extern IntPtr WindowFromPoint(long point);
[DllImport("user32.dll")] public static extern IntPtr GetAncestor(IntPtr window, uint flags);
'@
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
$center = [long]($b.Width / 2) -bor ([long]($b.Height / 2) -shl 32)
Wait-For 'the new window on top of the others' 20 {
  [Native.User32]::GetAncestor([Native.User32]::WindowFromPoint($center), 2) -eq (Get-Process SubPas).MainWindowHandle
}
Start-Sleep 2
Save-Screen '8-updated'
Get-Process SubPas | Stop-Process
Stop-Process $server

Write-Host 'Remove the app'
Start-Sleep 2
Start-Process "$app\uninstall.exe" -ArgumentList '/S' -Wait
Wait-For 'the uninstaller' 30 { -not (Test-Path "$app\SubPas.exe") }
Write-Host 'Everything works.'
