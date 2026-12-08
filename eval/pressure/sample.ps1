# sample.ps1 - B-line resource sampler (BENCHMARK.md section 4.4).
# Output monitor.csv: ts, rss_mb, cpu_sec, handles, threads.
# Keep this file ASCII-only: Windows PowerShell 5.1 misreads UTF-8 without BOM.
param(
    [string]$ProcName = 'lite-harness-server',
    [string]$OutFile = 'monitor.csv',
    [int]$IntervalSec = 1
)

"ts,rss_mb,cpu_sec,handles,threads" | Set-Content $OutFile
while ($true) {
    $p = Get-Process -Name $ProcName -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($p) {
        $row = '{0},{1:F1},{2:F2},{3},{4}' -f (Get-Date -Format o), ($p.WorkingSet64 / 1MB), $p.TotalProcessorTime.TotalSeconds, $p.HandleCount, $p.Threads.Count
        Add-Content $OutFile $row
    }
    Start-Sleep -Seconds $IntervalSec
}
