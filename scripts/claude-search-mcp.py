#!/usr/bin/env python3
"""Stdio MCP adapter for the gateway's authorized search endpoints (stdlib only)."""
import json
import os
import sys
import urllib.error
import urllib.request


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def search(arguments):
    query = arguments.get('query')
    count = arguments.get('max_results', 5)
    if not isinstance(query, str) or not 2 <= len(query.strip()) <= 4096:
        raise ValueError('query must contain 2–4096 characters')
    if type(count) is not int or not 1 <= count <= 10:
        raise ValueError('max_results must be an integer between 1 and 10')
    provider = os.environ.get('CODEARTS_SEARCH_PROVIDER', 'external')
    base = os.environ['CODEARTS_BASE_URL'].rstrip('/')
    if provider == 'external':
        path, body = '/v1/search', {'query': query, 'max_results': count}
    elif provider in ('teleagent', 'mobileclaw', 'workbuddy'):
        path = '/v1/search/messages'
        body = {'model': provider + '/cn/web-search', 'stream': False, 'max_results': count,
                'tools': [{'type': 'web_search_20250305', 'name': 'web_search'}],
                'messages': [{'role': 'user', 'content': query}]}
    else:
        raise ValueError('Unknown search provider')
    request = urllib.request.Request(base + path, data=json.dumps(body).encode(), headers={
        'Authorization': 'Bearer ' + os.environ['CODEARTS_API_KEY'], 'Content-Type': 'application/json'})
    try:
        with urllib.request.build_opener(NoRedirect()).open(request, timeout=90) as response:
            raw = response.read(2 * 1024 * 1024 + 1)
            if len(raw) > 2 * 1024 * 1024:
                raise ValueError('Search response exceeds 2 MiB')
            result = json.loads(raw)
    except urllib.error.HTTPError as exc:
        raise ValueError('Gateway search HTTP %d; check search configuration and group authorization' % exc.code) from None
    return result.get('results', result.get('content', result))


def dispatch(message):
    method = message.get('method')
    if method == 'initialize':
        return {'protocolVersion': '2024-11-05', 'capabilities': {'tools': {}},
                'serverInfo': {'name': 'codearts-search', 'version': '1.0.0'}}
    if method == 'ping':
        return {}
    if method == 'tools/list':
        return {'tools': [{'name': 'web_search', 'description': 'Search the web via the configured CodeArts gateway service. Returns source links and excerpts.',
                          'inputSchema': {'type': 'object', 'properties': {'query': {'type': 'string', 'minLength': 2, 'maxLength': 4096},
                              'max_results': {'type': 'integer', 'minimum': 1, 'maximum': 10}}, 'required': ['query'], 'additionalProperties': False}}]}
    if method == 'tools/call':
        params = message.get('params') or {}
        try:
            if params.get('name') != 'web_search':
                raise ValueError('Unknown tool')
            result = search(params.get('arguments') or {})
            return {'content': [{'type': 'text', 'text': json.dumps(result, ensure_ascii=False)}]}
        except (ValueError, OSError, KeyError, TypeError) as exc:
            # Transport errors may contain URLs; never forward credentials or headers.
            text = str(exc) if isinstance(exc, ValueError) else 'Gateway search unavailable (' + type(exc).__name__ + ')'
            return {'isError': True, 'content': [{'type': 'text', 'text': text}]}
    raise LookupError('Method not found')


def main():
    for line in sys.stdin:
        try:
            message = json.loads(line)
            if not isinstance(message, dict):
                raise ValueError('Invalid request')
            if 'id' not in message:
                continue
            try:
                response = {'jsonrpc': '2.0', 'id': message['id'], 'result': dispatch(message)}
            except LookupError:
                response = {'jsonrpc': '2.0', 'id': message['id'], 'error': {'code': -32601, 'message': 'Method not found'}}
        except (ValueError, TypeError):
            response = {'jsonrpc': '2.0', 'id': None, 'error': {'code': -32700, 'message': 'Invalid JSON request'}}
        print(json.dumps(response, ensure_ascii=False), flush=True)


if __name__ == '__main__':
    main()
