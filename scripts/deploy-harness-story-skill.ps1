$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$source = Join-Path $repo 'integrations/harness'
$container = 'ai-gateway-harness'
$temporary = '/tmp/story-skill-' + [guid]::NewGuid().ToString('N')
function Docker([string[]]$Arguments) {
  $result = & docker.exe @Arguments
  if ($LASTEXITCODE -ne 0) { throw "Story skill operation failed: $($Arguments[0])" }
  return $result
}
if ((Docker @('inspect','--format','{{.State.Health.Status}}',$container)).Trim() -ne 'healthy') {
  throw 'Harness is not healthy; no changes made.'
}
$before = (Docker @('inspect','--format','{{.Id}} {{.State.StartedAt}}',$container)).Trim()
$null = Docker @('exec',$container,'mkdir','-m','700',$temporary)
try {
  # Docker cp cannot reliably access a container tmpfs on Docker Desktop.
  # Transfer bytes through the container's own Node process as its normal user.
  $payload = [ordered]@{}
  foreach ($file in Get-ChildItem -LiteralPath (Join-Path $source 'skills/story-writing') -File -Recurse) {
    $relative = [IO.Path]::GetRelativePath((Join-Path $source 'skills'),$file.FullName).Replace('\','/')
    $payload[$relative] = [Convert]::ToBase64String([IO.File]::ReadAllBytes($file.FullName))
  }
  foreach ($file in @('install-story-skill.mjs','story-skill.test.mjs','story-skill-production-check.mjs')) {
    $payload[$file] = [Convert]::ToBase64String([IO.File]::ReadAllBytes((Join-Path $source "tools/$file")))
  }
  $transfer = 'import {mkdir,writeFile} from "node:fs/promises"; import {dirname,resolve,sep} from "node:path"; let input=""; for await(const c of process.stdin) input+=c; const root=resolve(process.argv[1]); if(!/^\/tmp\/story-skill-[a-f0-9]{32}$/.test(root)) throw Error("Invalid staging path"); for(const [name,data] of Object.entries(JSON.parse(input))){const target=resolve(root,name); if(!target.startsWith(root+sep)) throw Error("Invalid file path"); await mkdir(dirname(target),{recursive:true}); await writeFile(target,Buffer.from(data,"base64"),{flag:"wx",mode:0o600});}'
  ($payload | ConvertTo-Json -Compress) | & docker.exe exec -i $container node --input-type=module -e $transfer $temporary
  if ($LASTEXITCODE -ne 0) { throw 'Skill bundle transfer failed.' }
  Docker @('exec','-e',"STORY_SKILL_SOURCE=$temporary/story-writing",$container,'node','--test',"$temporary/story-skill.test.mjs")
  Docker @('exec',$container,'node',"$temporary/install-story-skill.mjs","$temporary/story-writing")
  Start-Sleep -Seconds 2
  Docker @('exec',$container,'node',"$temporary/story-skill-production-check.mjs")
  if ((Docker @('inspect','--format','{{.Id}} {{.State.StartedAt}}',$container)).Trim() -ne $before) {
    throw 'Harness unexpectedly restarted during skill installation.'
  }
} finally {
  $null = Docker @('exec',$container,'node','--input-type=module','-e',
    'import {rm} from "node:fs/promises"; const p=process.argv[1]; if(!/^\/tmp\/story-skill-[a-f0-9]{32}$/.test(p)) throw Error("Invalid staging path"); await rm(p,{recursive:true,force:true});',$temporary)
}
'Story-writing skill installed in the persistent Harness volume; live discovery verified; no service restart or model request.'
