#!/usr/bin/env python3
"""Socket-activated worker for one managed Linux installation."""
import argparse
import contextlib
import fcntl
import json
import os
from pathlib import Path
import platform
import re
import shutil
import socket
import subprocess
import sys
import tarfile
import tempfile

STABLE = re.compile(r'v\d+\.\d+\.\d+')
BUSY = {'preparing', 'restarting'}


def atomic_write(path, value):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as stream:
        stream.write(value)
    os.replace(stream.name, path)


def read_state(directory):
    path = directory / 'state.json'
    return json.loads(path.read_text()) if path.exists() else {'phase': 'idle', 'target': ''}


def record(directory, phase, target='', message=''):
    state = {'phase': phase, 'target': target}
    if message:
        state['message'] = message
    atomic_write(directory / 'state.json', json.dumps(state).encode())
    return state


def run_command(args):
    # stdout belongs to the socket protocol. Send operational logs to journald.
    subprocess.run(args, check=True, stdin=subprocess.DEVNULL, stdout=sys.stderr)


def installed(root):
    return json.loads((root / 'current/manifest.json').read_text())['version']


def newer(target, current):
    match = re.fullmatch(r'(v\d+\.\d+\.\d+)(-local\.\d{8,14})?', current)
    if not STABLE.fullmatch(target) or not match:
        return False
    def parts(tag):
        return tuple(map(int, tag[1:].split('.')))
    return (parts(target), True) > (parts(match[1]), not bool(match[2]))


def older(target, current):
    return isinstance(target,str) and STABLE.fullmatch(target) and newer(current.split('-local.')[0], target)


class RollbackIncompatible(Exception):
    pass


def check_rollback(root, output, target):
    arch = {'x86_64':'amd64', 'aarch64':'arm64'}[platform.machine()]
    with tarfile.open(output / f'codearts2api-panel-{target}-linux-{arch}.tar.gz', 'r:gz') as package:
        info = package.getmember('manifest.json')
        if not info.isfile() or info.size > 16*1024*1024:
            raise ValueError('invalid manifest')
        meta = json.load(package.extractfile(info))
    current = json.loads((root/'current/manifest.json').read_text())
    if meta.get('version') != target or meta.get('schema') != current['schema']:
        raise RollbackIncompatible('目标版本与当前数据格式不兼容，服务继续运行。')


def prepare(root, directory, target):
    with tempfile.TemporaryDirectory(dir=directory) as temp:
        output = Path(temp) / 'verified'
        run_command(['/bin/sh', str(root / 'current/install.sh'), 'download', '--version', target,
                     '--output', str(output), '--non-interactive'])
        if older(target, installed(root)):
            check_rollback(root, output, target)
        staged = directory / 'staged'
        if staged.exists():
            shutil.rmtree(staged)
        output.rename(staged)


def apply(root, directory, target):
    staged = directory / 'staged'
    arch = {'x86_64': 'amd64', 'aarch64': 'arm64'}[platform.machine()]
    name = f'codearts2api-panel-{target}-linux-{arch}.tar.gz'
    sums = {name.lstrip('*'): digest for digest, name in (line.split() for line in (staged / 'SHA256SUMS').read_text().splitlines())}
    undo = older(target, installed(root))
    tool = root/'current/panelctl.py' if undo else staged/'panelctl.py'
    run_command(['/usr/bin/python3','-I',str(tool),'rollback' if undo else 'upgrade','--root',str(root),
                 '--archive',str(staged/name),'--sha256',sums[name]] + ([] if undo else ['--migrate-schema']))
    if installed(root) != target:
        raise RuntimeError('unexpected running release')
    shutil.rmtree(staged)


def restart(root, cfg):
    # Share the operation lock with CLI upgrades and recovery.
    import importlib.util
    spec = importlib.util.spec_from_file_location('panel_ops', root / 'current/panelctl.py')
    ops = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(ops)
    with ops.operation_lock(root):
        if (root / 'schema-migration.json').exists():
            raise RuntimeError('pending migration')
        run_command(['/usr/bin/systemctl', 'restart', cfg['unit']])
        ops.wait_health('http://127.0.0.1:' + str(cfg['port']))
        ops.verify_process(cfg['unit'], (root / 'current/codearts2api-panel').resolve(), system=True)


def handle(root, cfg, request, reply):
    action, target = request.get('action'), request.get('target', '')
    directory = root / 'web-maintenance'
    with (directory / 'lock').open('a') as lock:
        state = read_state(directory)
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            reply(state if action == 'status' else {**state, 'error': 'busy'})
            return
        state = read_state(directory)
        if state['phase'] in BUSY:
            state = record(directory, 'failed', state['target'])
        if action == 'status':
            reply(state)
            return
        if action == 'update' and isinstance(target, str) and newer(target, installed(root)):
            phase = 'preparing'
        elif action == 'rollback' and older(target, installed(root)):
            phase = 'preparing'
        elif action == 'restart' and target == (state['target'] if state['phase'] == 'ready' else ''):
            phase = 'restarting'
        else:
            reply({**state, 'error': 'invalid'})
            return
        state = record(directory, phase, target)
        with contextlib.suppress(OSError):
            reply(state)
        try:
            if phase == 'preparing':
                prepare(root, directory, target)
                record(directory, 'ready', target)
            elif target:
                apply(root, directory, target)
                record(directory, 'done', target)
            else:
                restart(root, cfg)
                record(directory, 'done')
        except RollbackIncompatible as exc:
            record(directory, 'failed', target, str(exc))
        except Exception:
            record(directory, 'failed', target)
            raise


def enable(root, cfg):
    if os.geteuid() or cfg.get('scope') != 'system' or not re.fullmatch(r'/[a-zA-Z0-9_./-]+', str(root)):
        raise ValueError('需要受管的 systemd 系统安装及管理员权限')
    for path in (root, *root.parents):
        if path.resolve() != path or path.stat().st_uid or path.stat().st_mode & 0o022:
            raise ValueError('安装目录必须由 root 管理')
    unit = cfg['unit']
    if not re.fullmatch(r'codearts2api(?:-[a-zA-Z0-9_-]+)?\.service', unit):
        raise ValueError('无效的受管单元')
    user = unit.removesuffix('.service')
    base = user + '-web-maintenance'
    directory = root / 'web-maintenance'
    directory.mkdir(mode=0o700, exist_ok=True)
    if directory.resolve() != directory or directory.stat().st_uid or directory.stat().st_mode & 0o077:
        raise ValueError('维护目录必须仅 root 可读写')
    worker = root / 'current/web_maintenance.py'
    if not worker.is_file():
        raise ValueError('请先安装包含网页维护组件的版本')
    units = Path('/etc/systemd/system')
    definitions = {
        base + '.socket': f'[Unit]\nDescription=Panel maintenance socket ({user})\n[Socket]\nListenStream={root}/web-maintenance.sock\nSocketGroup={user}\nSocketMode=0660\nAccept=yes\nRemoveOnStop=yes\n[Install]\nWantedBy=sockets.target\n',
        base + '@.service': f'[Unit]\nDescription=Panel maintenance operation ({user})\n[Service]\nExecStart=/usr/bin/python3 -I {worker} --root {root}\nStandardInput=socket\nStandardOutput=socket\nStandardError=journal\nUMask=0077\n',
    }
    for name, content in definitions.items():
        path = units / name
        if path.exists() and path.read_text() != content:
            raise ValueError('同名 systemd 单元已有不同配置')
    for name, content in definitions.items():
        atomic_write(units / name, content.encode())
        (units / name).chmod(0o644)
    run_command(['/usr/bin/systemctl', 'daemon-reload'])
    run_command(['/usr/bin/systemctl', 'enable', '--now', base + '.socket'])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--root', type=Path, default=Path(__file__).resolve().parents[2])
    parser.add_argument('--rollback', metavar='VERSION')
    parser.add_argument('--enable', action='store_true')
    args = parser.parse_args()
    cfg = json.loads((args.root / 'installation.json').read_text())
    if args.rollback:
        def accepted(reply):
            if reply.get('error'):
                raise SystemExit('操作未接受，请检查版本及维护状态')
        handle(args.root,cfg,{'action':'rollback','target':args.rollback},accepted)
        state = read_state(args.root/'web-maintenance')
        if state['phase'] != 'ready':
            raise SystemExit(state.get('message','回退准备失败'))
        handle(args.root,cfg,{'action':'restart','target':args.rollback},accepted)
        return
    if args.enable:
        enable(args.root, cfg)
        return
    conn = socket.fromfd(0, socket.AF_UNIX, socket.SOCK_STREAM)
    conn.settimeout(3)
    with conn, conn.makefile('rb') as stream:
        request = json.loads(stream.readline(512))
        handle(args.root, cfg, request, lambda value: conn.sendall(json.dumps(value).encode() + b'\n'))


if __name__ == '__main__':
    main()
