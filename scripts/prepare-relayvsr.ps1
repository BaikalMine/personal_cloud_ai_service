param([string]$ModelsDirectory='C:/Work/ComfyUI/models')
$ErrorActionPreference='Stop'
$revision='ba556c9fab83606eb82285b7eb3a9375232744b6'
$files=@(
 @{folder='diffusion_models';name='relayvsr_x2_lightx2v_int8_convrot.safetensors';size=5163295248;sha='240e75e0c17cf2845d559b25254a230ff7458f81449d7a8c5e7e3fb8275c7b3c'},
 @{folder='diffusion_models';name='relayvsr_x4_int8_convrot.safetensors';size=5164179952;sha='21303b3c5f9ab4e1fd3fe00df5dd2e0b343f0cf2e3d269e03a9872000a313a2e'},
 @{folder='vae';name='relayvsr_flash_vae_x2_fp32.safetensors';size=127759464;sha='b5bb0339acb5b52545911ea29a51b4c5b805776a779222b5a14591571f42e21c'},
 @{folder='vae';name='relayvsr_flash_vae_x4_fp32.safetensors';size=127759784;sha='7b8b8c99275fd5c4501b0589cc7b4c4506456a5df83160ef4e207e147b30f714'}
)
foreach($file in $files){
 $folder=Join-Path (Join-Path $ModelsDirectory $file.folder) 'RelayVSR'
 $null=New-Item -ItemType Directory -Path $folder -Force
 $dest=Join-Path $folder $file.name
 if(Test-Path -LiteralPath $dest){
  if((Get-Item -LiteralPath $dest).Length -eq $file.size -and (Get-FileHash -LiteralPath $dest -Algorithm SHA256).Hash.ToLowerInvariant() -eq $file.sha){Write-Output "Verified $($file.name)";continue}
  throw "Existing model differs: $dest"
 }
 $partial="$dest.partial"
 & curl.exe --fail --location --retry 3 --continue-at - --output $partial "https://huggingface.co/Comfy-Org/RelayVSR/resolve/$revision/$($file.folder)/$($file.name)?download=true"
 if($LASTEXITCODE -ne 0){throw "Download failed: $($file.name)"}
 if((Get-Item -LiteralPath $partial).Length -ne $file.size -or (Get-FileHash -LiteralPath $partial -Algorithm SHA256).Hash.ToLowerInvariant() -ne $file.sha){throw "Model checksum mismatch: $($file.name)"}
 Move-Item -LiteralPath $partial -Destination $dest
 Write-Output "Installed verified $($file.name)"
}
