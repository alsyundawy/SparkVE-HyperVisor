# Reproducible Windows VM Storage Benchmark Harness (WIN-04)
# Runs inside a licensed Windows guest using Microsoft DiskSpd (never fabricated).
param(
  [string]$DiskSpdPath = "C:\Tools\diskspd.exe",
  [string]$TestFile = "C:\sparkve-bench.dat",
  [string]$OutCsv = "C:\sparkve-diskspd-results.csv",
  [int]$DurationSec = 30
)

$ErrorActionPreference = "Stop"
if (-not (Test-Path $DiskSpdPath)) {
  throw "DiskSpd not found at $DiskSpdPath. Download official Microsoft DiskSpd before running."
}

$profiles = @(
  @{ Name = "4k-rand-read";  Args = "-b4K -d$DurationSec -o32 -t4 -r -w0 -Sh -L -c1G" },
  @{ Name = "4k-rand-write"; Args = "-b4K -d$DurationSec -o32 -t4 -r -w100 -Sh -L -c1G" },
  @{ Name = "64k-seq-read";  Args = "-b64K -d$DurationSec -o16 -t4 -si -w0 -Sh -L -c1G" },
  @{ Name = "1m-seq-write";  Args = "-b1M -d$DurationSec -o8 -t2 -si -w100 -Sh -L -c1G" }
)

"profile,raw_summary" | Out-File -FilePath $OutCsv -Encoding utf8
foreach ($p in $profiles) {
  Write-Output "Running $($p.Name)..."
  $out = & $DiskSpdPath ($p.Args.Split(" ") + $TestFile) | Out-String
  $line = ($out -split "`r?`n" | Where-Object { $_ -match "total:" } | Select-Object -First 1)
  "$($p.Name),`"$($line -replace '\"','''')`"" | Add-Content -Path $OutCsv
}
if (Test-Path $TestFile) { Remove-Item -Force $TestFile }
Write-Output "Saved empirical benchmark output to $OutCsv"
