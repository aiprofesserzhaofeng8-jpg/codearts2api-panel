#!/usr/bin/env python3
"""Roll back a running production Compose instance from its deployment directory."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile


def command(*args):
    return subprocess.check_output(args, text=True).strip()


def rollback(target):
    if not re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+', target):
        raise ValueError('请选择正式版本')
    if os.getenv('CODEARTS_IMAGE'):
        raise ValueError('请先取消 shell 中的 CODEARTS_IMAGE 覆盖，使用部署目录的 .env')
    image = 'ghcr.io/aiprofesserzhaofeng8-jpg/codearts2api-panel:' + target
    compose = ('docker', 'compose', '--env-file', '.env', '-f', 'compose.production.yml')
    service = 'codearts2api'
    cid = command(*compose, 'ps', '-q', service)
    current = command('docker', 'exec', cid, 'codearts2api', '-version').removeprefix('codearts2api ')
    def version(v):
        return tuple(map(int,v.split('-local.')[0].removeprefix('v').split('.')))
    if version(target) >= version(current):
        raise ValueError('请选择低于当前版本的正式版')
    env = Path('.env')
    old = env.read_text()
    updated, n = re.subn(r'(?m)^CODEARTS_IMAGE=.*$', 'CODEARTS_IMAGE=' + image, old)
    if n != 1:
        raise ValueError('.env 应包含一项 CODEARTS_IMAGE')
    command('docker', 'pull', image)
    def precheck():
        report=json.loads(command('docker','run','--rm','--network','none','--volumes-from',cid+':ro',image,
                                  '-check-state-migration','/data/codearts2api-data.json'))
        if not report.get('ready') or report['from_schema'] != report['to_schema'] or report['conflicts']:
            raise ValueError('目标版本与当前数据格式不兼容')
    precheck()
    backup = Path(tempfile.mkdtemp(prefix='before-rollback-', dir=Path.cwd()))
    (backup / 'previous.env').write_text(old)
    command(*compose, 'stop', '-t', '30', service)
    try:
        command('docker','cp',cid+':/data',str(backup/'data'))
        precheck()
        with tempfile.NamedTemporaryFile('w',dir=env.parent,delete=False) as f:
            f.write(updated)
        os.replace(f.name,env)
    except Exception:
        command(*compose,'start',service)
        raise
    command(*compose,'up','-d','--wait',service)
    new_id=command(*compose,'ps','-q',service)
    if command('docker','exec',new_id,'codearts2api','-version') != 'codearts2api '+target:
        raise ValueError('运行版本与所选版本不一致')
    print('回退完成。回退前的数据保存在', backup)


if __name__ == '__main__':
    if len(sys.argv)!=2:
        sys.exit('用法：python3 docker_rollback.py vX.Y.Z')
    rollback(sys.argv[1])
