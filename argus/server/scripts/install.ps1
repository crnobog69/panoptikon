# Downloads Iris from Argus, installs it for this user and connects it. {{…}} is filled in by Argus.
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue' # drawing the progress makes old PowerShell download many times slower
  $setup = Join-Path ([IO.Path]::GetTempPath()) ('iris-setup-' + [guid]::NewGuid().ToString('N') + '.exe')
  try {
    Write-Host 'Преузимам Iris…'
    Invoke-WebRequest -UseBasicParsing 'http://{{server}}/iris/iris-setup.exe' -OutFile $setup
    # not Get-FileHash: started from PowerShell 7, the old PowerShell may not find it
    $sum = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash([IO.File]::ReadAllBytes($setup))) -replace '-'
    if ($sum -ne '{{sha256}}') { throw 'Преузета датотека није исправна. Покушај поново.' }
    Write-Host 'Инсталирам…'
    $p = Start-Process $setup -ArgumentList '/quiet' -PassThru
    $null = $p.Handle # without this the exit code gets lost
    $p.WaitForExit()  # not Start-Process -Wait, which would also wait for Iris itself
    if ($p.ExitCode -ne 0) { throw 'Инсталација није успела. Преузми iris-setup.exe ручно, па ће рећи зашто.' }
  } catch {
    Write-Host $_.Exception.Message -ForegroundColor Red
    return
  } finally {
    Remove-Item $setup -Force -ErrorAction SilentlyContinue
  }
  $dir = if ($env:IRIS_DIR) { $env:IRIS_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\Iris' }
  & (Join-Path $dir 'iris.exe') connect '{{code}}'
}
