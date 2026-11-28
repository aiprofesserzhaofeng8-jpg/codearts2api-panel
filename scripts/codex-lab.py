#!/usr/bin/env python3
"""Isolated Codex lab with the gateway's authorized native model picker."""
import argparse
import getpass
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import urllib.error
import urllib.request

ROOT = Path.home() / '.local/share/codex-codearts-lab'
BASE = 'http://127.0.0.1:10087'
INSTRUCTIONS = ('You are a coding assistant working in an isolated test workspace. '
                'Follow the user instructions, use tools to inspect and edit the workspace, '
                'verify changes, and report results accurately. Preserve existing files. '
                'Use the built-in web tool for web searches when needed. '
                'Do not modify other Codex installations, configurations, credentials, or sessions.')
LEVELS = {'minimal', 'low', 'medium', 'high', 'xhigh', 'max'}

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def write_private(path, value):
    path.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
    fd, temp = tempfile.mkstemp(dir=path.parent, prefix='.lab-')
    try:
        with os.fdopen(fd, 'w') as f:
            f.write(value)
        os.replace(temp, path)
    finally:
        if os.path.exists(temp):
            os.unlink(temp)


def build_catalog(rows):
    models, skipped = [], []
    for row in rows:
        model = row['id']
        p = row.get('client_profile') or {}
        if p.get('client_compatibility', {}).get('exportable') is False or not p.get('context_window'):
            skipped.append({'model': model, 'reason': '缺少客户端参数或不适合对话客户端'})
            continue
        reasoning = p.get('reasoning_control') or {}
        control = ((reasoning.get('capability') or {}).get('controls') or {}).get('responses') or {}
        levels = control.get('effort_levels', []) if reasoning.get('mode') == 'validated' and control.get('status') == 'supported' else []
        if any(level not in LEVELS for level in levels):
            raise ValueError('Unknown effort metadata for ' + model)
        default = reasoning.get('default_effort')
        if default not in levels:
            default = 'medium' if 'medium' in levels else (levels[0] if levels else None)
        context = p['context_window']
        models.append({
            'slug': model, 'display_name': model,
            'description': '',
            'default_reasoning_level': default,
            'supported_reasoning_levels': [{'effort': x, 'description': '使用网关 ' + x + ' 档位'} for x in levels],
            'shell_type': 'unified_exec', 'visibility': 'list', 'supported_in_api': True,
            'priority': 0 if model == 'kimi-k3' else 1,
            'base_instructions': INSTRUCTIONS,
            'support_verbosity': False, 'supports_reasoning_summaries': bool(levels),
            'supports_reasoning_summary_parameter': bool(levels),
            'default_reasoning_summary': 'auto' if levels else 'none',
            'apply_patch_tool_type': 'freeform',
            'truncation_policy': {'mode': 'bytes', 'limit': 10000},
            'context_window': context, 'max_context_window': context,
            'auto_compact_token_limit': min(45000, int(context * 0.7)),
            'effective_context_window_percent': 95,
            'input_modalities': p.get('input_modalities') or ['text'],
            'experimental_supported_tools': [],
            'supports_search_tool': bool(p.get('codex', {}).get('standalone_web_search')),
        })
    if not models:
        raise ValueError('No authorized models have usable client profiles')
    return {'models': models}, skipped


def prepare(root, base, key):
    req = urllib.request.Request(base + '/v1/models', headers={'Authorization': 'Bearer ' + key})
    with urllib.request.build_opener(NoRedirect()).open(req, timeout=30) as response:
        catalog, skipped = build_catalog(json.load(response)['data'])
    home, workspace = root / 'home', root / 'workspace'
    for path in (root, home, workspace):
        path.mkdir(parents=True, mode=0o700, exist_ok=True)
    write_private(home / 'models.json', json.dumps(catalog, ensure_ascii=False, indent=2))
    write_private(root / 'catalog-report.json', json.dumps({'included': len(catalog['models']), 'skipped': skipped}, ensure_ascii=False, indent=2))
    config = home / 'config.toml'
    if not config.exists():
        default = next((m['slug'] for m in catalog['models'] if m['slug'] == 'kimi-k3'), catalog['models'][0]['slug'])
        # Codex may persist menu choices here; subsequent launches preserve them.
        write_private(config, 'model = ' + json.dumps(default) + '\n')
    guide = workspace / 'README.md'
    if not guide.exists():
        write_private(guide, '# Codex API 测试工作区\n\n输入 `/model` 切换模型，再选择思考等级。\n'
                      '可以在这里创建文件、修改代码和运行测试。默认禁止提权。\n'
                      '使用 `codex-codearts-lab resume` 恢复这里的会话。\n'
                      '模型列表在每次启动时刷新；缺少参数的模型见上级 catalog-report.json。\n')
    env = os.environ.copy()
    env.update(CODEX_HOME=str(home), CODEARTS_API_KEY=key)
    for name in ('OPENAI_API_KEY', 'OPENAI_BASE_URL', 'CODEX_THREAD_ID'):
        env.pop(name, None)
    settings = {
        'model_provider': 'codearts_lab', 'model_catalog_json': str(home / 'models.json'),
        'model_providers.codearts_lab.name': 'CodeArts Lab',
        'model_providers.codearts_lab.base_url': base + '/v1',
        'model_providers.codearts_lab.env_key': 'CODEARTS_API_KEY',
        'model_providers.codearts_lab.wire_api': 'responses',
        'model_providers.codearts_lab.requires_openai_auth': False,
        'model_providers.codearts_lab.supports_websockets': False,
        'model_providers.codearts_lab.supports_standalone_web_search': True,
        'features.standalone_web_search': True, 'web_search': 'live',
        'cli_auth_credentials_store': 'file',
        'sandbox_mode': 'workspace-write', 'approval_policy': 'never',
        'sandbox_workspace_write.network_access': False,
        'sandbox_workspace_write.exclude_tmpdir_env_var': True,
        'sandbox_workspace_write.exclude_slash_tmp': True,
    }
    command = ['codex']
    for name, value in settings.items():
        command += ['-c', name + '=' + json.dumps(value)]
    return command, env, workspace, len(catalog['models']), skipped


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--check', action='store_true', help='Refresh model catalog and check sandbox without calling a model')
    parser.add_argument('--url', default=BASE)
    args, extra = parser.parse_known_args()
    if extra[:1] == ['--']:
        extra = extra[1:]
    key = os.environ.get('CODEARTS_API_KEY')
    if not key:
        if not sys.stdin.isatty():
            raise ValueError('Set CODEARTS_API_KEY or run interactively')
        key = getpass.getpass('CodeArts API key (not saved): ').strip()
    if not key:
        raise ValueError('API key is required')
    spec = importlib.util.spec_from_file_location('connect', Path(__file__).with_name('connect-client.py'))
    connect = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(connect)
    base = connect.normalize_url(args.url)
    cmd, env, workspace, count, skipped = prepare(ROOT, base, key)
    # Check under the same isolated state directory, not the existing Codex home.
    probe = subprocess.run(['codex', 'sandbox', '-c', 'sandbox_mode="read-only"', '--', '/bin/true'],
                           env=env, cwd=workspace, capture_output=True, timeout=15)
    if probe.returncode:
        raise ValueError('Codex sandbox preflight failed; no model request sent')
    print(f'CodeArts Lab: {count} models; {len(skipped)} excluded. /model selects model and effort.\nWorkspace: {workspace}', file=sys.stderr)
    if args.check:
        return 0
    return subprocess.call(cmd + extra, env=env, cwd=workspace)

if __name__ == '__main__':
    try:
        raise SystemExit(main())
    except (ValueError, OSError, urllib.error.URLError) as exc:
        print('Lab setup failed: ' + (str(exc) if isinstance(exc, ValueError) else type(exc).__name__), file=sys.stderr)
        raise SystemExit(1)
