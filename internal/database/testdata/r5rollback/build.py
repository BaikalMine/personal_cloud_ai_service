#!/usr/bin/env python3
"""Build a no-migration R5/107 rollback bridge from reviewed, pinned local Git objects."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess as sp
import tarfile
import tempfile

# Same source tree in either the standalone recovery bundle or the GitHub recovery branch.
TREE = 'c2cd34e636fcefbd19af6dba0de96310e25d4544'
RECOVERY_REV = '584488d96c6586484c0d5e6dedb80e09ee441299'
VERSION = 'r5-rollback-bridge-107-v1'
EXPECTED_BINARY_SHA256 = '13f9ccdbb119a5e7d0bf79ed8e51f9168b851287b0f034d726247925e9bc6d32'
HERE = Path(__file__).resolve().parent


def replace_once(path, before, after):
    contents = path.read_bytes()
    if contents.count(before) != 1:
        raise SystemExit(f'Unexpected pinned source layout: {path.name}')
    path.write_bytes(contents.replace(before, after))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--repo', required=True, type=Path, help='local clone containing the pinned recovery tree')
    parser.add_argument('--out', required=True, type=Path, help='new output directory')
    parser.add_argument('--with-test-witness', action='store_true', help='also compile a local synthetic test binary, not a release artifact')
    args = parser.parse_args()
    repo, out = args.repo.resolve(), args.out.resolve()
    env = dict(os.environ, GOENV='off', GOWORK='off', GOTOOLCHAIN='local', GOPROXY='off', GOFLAGS='', GOEXPERIMENT='', CGO_ENABLED='0', GOOS='linux', GOARCH='amd64', GOAMD64='v1')
    if sp.check_output(['go','version'],env=env,text=True).strip()!='go version go1.26.6 linux/amd64':
        raise SystemExit('Use the pinned Go 1.26.6 linux/amd64 toolchain')
    if sp.check_output(['git','-C',repo,'cat-file','-t',TREE],text=True).strip()!='tree':
        raise SystemExit('Pinned recovery tree unavailable; do not substitute a branch tip')
    out.mkdir(mode=0o700,parents=False,exist_ok=False)
    with tempfile.TemporaryDirectory() as tmp:
        stage=Path(tmp)/'src';stage.mkdir();archive=Path(tmp)/'source.tar'
        sp.run(['git','-C',repo,'archive','--format=tar','-o',archive,TREE],check=True)
        with tarfile.open(archive) as tar:
            tar.extractall(stage,filter='data')
        # Both release-validation and normal startup must use the exact same
        # read-only gate. Nothing else from the forward candidate is imported.
        app=stage/'internal/gateway/app.go'
        for entry in (b'database.Migrate(startupCtx, db)',b'database.RequireCurrentSchema(startupCtx, db)'):
            replace_once(app,entry,b'database.RequireR5BridgeSchema(startupCtx, db)')
        shutil.copyfile(HERE.parent.parent/'r5_bridge_schema.go',stage/'internal/database/r5_bridge_schema.go')
        main=stage/'cmd/gateway/main.go'
        replace_once(main,b'flag.Parse()',b'bridgeCheck := flag.Bool("rollback-schema-check", false, "check exact R5/107 rollback schema, without starting services")\n\tflag.Parse()\n\tif *bridgeCheck { os.Exit(rollbackSchemaCheck()) }')
        shutil.copyfile(HERE/'probe.go',stage/'cmd/gateway/rollback_schema_check.go')
        flags=['-mod=readonly','-buildvcs=false','-trimpath']
        ld=f'-s -w -X ai-access-gateway/internal/buildinfo.Version={VERSION} -X ai-access-gateway/internal/buildinfo.Revision={RECOVERY_REV} -X ai-access-gateway/internal/buildinfo.Modified=true'
        sp.run(['go','build',*flags,'-ldflags',ld,'-o',out/'gateway','./cmd/gateway'],cwd=stage,env=env,check=True)
        if args.with_test_witness:
            w=stage/'internal/store/r5_bridge_witness_test.go';shutil.copyfile(HERE/'witness.go',w)
            (out/'drill-only').mkdir()
            sp.run(['go','test',*flags,'-c','-o',out/'drill-only/witness.test','./internal/store'],cwd=stage,env=env,check=True)
    digest=hashlib.sha256((out/'gateway').read_bytes()).hexdigest()
    if digest != EXPECTED_BINARY_SHA256:
        raise SystemExit('Bridge digest differs from the independently reproduced artifact; do not use this output')
    (out/'gateway.sha256').write_text(f'{digest}  gateway\n')
    report=json.loads(sp.check_output([out/'gateway','-version-json'],text=True))
    if report['build']['version']!=VERSION or report['build']['revision']!=RECOVERY_REV:
        raise SystemExit('Unexpected bridge identity')
    print(f'{VERSION}: sha256:{digest}, recovery tree {TREE}')

if __name__=='__main__':
    main()
