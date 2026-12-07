param([string]$StageDirectory='artifacts/krea2-full-20261013',[string]$ComfyDirectory='C:/Work/ComfyUI',[string]$PythonExecutable='C:/Work/Python312/python.exe')
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$stage=Join-Path $repo $StageDirectory
$runtime=Join-Path $stage 'comfy-stage'
if(Get-NetTCPConnection -LocalPort 18188 -State Listen -ErrorAction SilentlyContinue){throw 'Staging port is already in use.'}
$custom=Join-Path $runtime 'custom_nodes'
$null=New-Item -ItemType Directory -Path $custom -Force
$packages=@{
 'ComfyUI_LC123_nodes'=(Join-Path $stage 'LC123')
 'ComfyUI_LC_MaskMaker_nodes'=(Join-Path $stage 'MaskMaker')
 'ComfyUI_LC_Vision_nodes'=(Join-Path $repo 'artifacts/krea2-full-20261013/Vision')
 'AI-Gateway-Krea2-Stage'=(Join-Path $repo 'integrations/comfy/krea2-full-stage')
 'AI-Gateway-Krea2-Ultra'=(Join-Path $repo 'integrations/comfy/krea2-ultra')
 'AI-Gateway-Krea2-Pro'=(Join-Path $repo 'integrations/comfy/krea2-full')
}
foreach($name in @('ComfyUI-KJNodes','rgthree-comfy','cg-use-everywhere','ComfyLiterals','comfyui-krea2edit','comfyui-krea2-controlnet','comfyui-krea-moodboards','ComfyUI-Conditioning-Rebalance','comfyui-custom-scripts','ComfyUI-mxToolkit','ComfyUI-vslinx-nodes','RES4LYF','comfyui_controlnet_aux')){
 $packages[$name]=Join-Path 'C:/Work/ComfyUI/custom_nodes' $name
}
if(Test-Path -LiteralPath (Join-Path $stage 'Krea2Edit')){$packages['comfyui-krea2edit']=Join-Path $stage 'Krea2Edit'}
foreach($name in $packages.Keys){
 $target=[IO.Path]::GetFullPath($packages[$name])
 $link=Join-Path $custom $name
 if(!(Test-Path -LiteralPath $target)){throw "Missing source package $name"}
 if(Test-Path -LiteralPath $link){
  $existing=Get-Item -LiteralPath $link
  if($existing.LinkType -ne 'Junction' -or [IO.Path]::GetFullPath($existing.Target) -ne $target){throw "Unexpected existing stage package $name"}
 }else{$null=New-Item -ItemType Junction -Path $link -Target $target}
}
$extra=Join-Path $stage 'stage-model-paths.yaml'
$lines=@('existing:','  base_path: C:/Work/ComfyUI/models')
foreach($name in @('diffusion_models','text_encoders','vae','loras','upscale_models','controlnet','model_patches','clip_vision','embeddings','LLM','sams','depthanything','luts')){$lines+="  ${name}: $name"}
$lines|Set-Content -LiteralPath $extra -Encoding utf8
$user=Join-Path $runtime 'user'
$null=New-Item -ItemType Directory -Path $user -Force
$database='sqlite:///'+(Join-Path $user 'comfyui.db').Replace('\','/')
$args=@('-X','utf8',"`"$(Join-Path $ComfyDirectory 'main.py')`"",'--cpu','--base-directory',"`"$runtime`"",'--user-directory',"`"$user`"",'--database-url',"`"$database`"",'--extra-model-paths-config',"`"$extra`"",'--listen','127.0.0.1','--port','18188','--disable-auto-launch','--disable-api-nodes','--preview-method','none')
$p=Start-Process -FilePath $PythonExecutable -ArgumentList $args -WindowStyle Hidden -WorkingDirectory $ComfyDirectory -RedirectStandardOutput (Join-Path $stage 'stage.stdout.log') -RedirectStandardError (Join-Path $stage 'stage.stderr.log') -PassThru
[pscustomobject]@{pid=$p.Id;executable='C:/Work/Python312/python.exe';port=18188;cpu=$true;runtime=$runtime}|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $stage 'stage-process.json') -Encoding utf8
"CPU staging server PID $($p.Id), port 18188. No prompts submitted."
