[CmdletBinding()]
param([ValidateRange(1,8)][int]$Parallelism=4)
$ErrorActionPreference='Stop'
$root='C:/Work/Models/harness-qwen4-q6'
$name='Qwen4-35B-A3B-Uncensored-Q6_K.gguf'
$url='https://huggingface.co/OpenUncensored/Qwen4-35B-A3B-Uncensored-GGUF/resolve/81a0b3d826fcfb27cdc3a04ee91df94218a451d7/'+$name
$size=51009596992L;$digest='ec86bd1014fd5b7fa216a745a90ccc67b9151f9e6be1cf022e2aa286f2e2db12'
$part=Join-Path $root "$name.part";$final=Join-Path $root $name
$block=256MB
function Plain([string]$p){if((Get-Item -LiteralPath $p -Force).Attributes -band [IO.FileAttributes]::ReparsePoint){throw "Redirected download path: $p"}}
Plain $root
if(Test-Path -LiteralPath $final){throw 'Final weights already exist; do not overwrite'}
if(!(Test-Path -LiteralPath $part)){$f=[IO.File]::Open($part,[IO.FileMode]::CreateNew);$f.Dispose()}
Plain $part
$chunks=Join-Path $root 'range-chunks-ec86bd10'
$null=New-Item -Path $chunks -ItemType Directory -Force
Plain $chunks
$main=[IO.File]::Open($part,[IO.FileMode]::Open,[IO.FileAccess]::Write,[IO.FileShare]::Read)
try{
    $start=$main.Length
    if($start -gt $size){throw 'Partial file is larger than published weights'}
    if([IO.DriveInfo]::new('C').AvailableFreeSpace -lt ($size-$start+10GB)){throw 'Not enough disk space for model and reserve'}
    while($start -lt $size){
        $ranges=@(for($i=0;$i -lt $Parallelism -and ($from=$start+($i*$block)) -lt $size;$i++){
            [pscustomobject]@{First=$from;Last=[Math]::Min($size-1,$from+$block-1)}
        })
        $complete=@($ranges|ForEach-Object -ThrottleLimit $Parallelism -Parallel {
            $ErrorActionPreference='Stop';$from=$_.First;$to=$_.Last;$len=$to-$from+1
            $total=$using:size;$dir=$using:chunks;$url=$using:url
            $piece=Join-Path $dir "$from-$to.bin"
            $scratch=$piece+'.part'
            foreach($file in @($piece,$scratch)){if(([IO.File]::Exists($file)) -and ((Get-Item -LiteralPath $file).Attributes -band [IO.FileAttributes]::ReparsePoint)){throw 'Redirected range file'}}
            if(![IO.File]::Exists($piece)){
                for($attempt=0;$attempt -lt 3;$attempt++){
                    $value=& curl.exe --disable --noproxy '*' --proto '=https' --proto-redir '=https' -fLsS --connect-timeout 10 --max-time 120 --speed-time 35 --speed-limit 32768 --max-filesize $len `
                        --range "$from-$to" --output $scratch --write-out '%{http_code} %header{content-range}' $url
                    if(!$LASTEXITCODE -and $value -ceq "206 bytes $from-$to/$total" -and (Get-Item -LiteralPath $scratch).Length -eq $len){
                        [IO.File]::Move($scratch,$piece);break
                    }
                }
            }
            if(![IO.File]::Exists($piece) -or (Get-Item -LiteralPath $piece).Length -ne $len){throw "Range unavailable: $from-$to"}
            [pscustomobject]@{First=$from;Last=$to;Path=$piece}
        } | Sort-Object First)
        if($complete.Count -ne $ranges.Count){throw 'At least one range did not complete; keeping the contiguous partial file and verified chunks'}
        foreach($row in $complete){
            if($row.First -ne $main.Length){throw 'Non-contiguous range; refusing append'}
            $main.Position=$main.Length
            $s=[IO.File]::OpenRead($row.Path)
            try{$s.CopyTo($main);$main.Flush($true)}finally{$s.Dispose()}
            if($main.Length -ne $row.Last+1){throw 'Short append'}
            [IO.File]::Delete($row.Path)
        }
        $start=$main.Length
        "DOWNLOADED $start/$size"
    }
}finally{$main.Dispose()}
if((Get-FileHash -LiteralPath $part -Algorithm SHA256).Hash -ine $digest){throw 'Full model SHA-256 does not match; not imported'}
[IO.File]::Move($part,$final)
"VERIFIED bytes=$size sha256=$digest path=$final"
