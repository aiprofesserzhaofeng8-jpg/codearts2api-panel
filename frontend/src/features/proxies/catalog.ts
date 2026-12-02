import type { components } from '../../api/generated/admin';
export type ProxyRow = components['schemas']['EgressProxy'];
export type Transfer = components['schemas']['TransferProxy'];
export const schemes = ['http', 'https', 'socks5', 'socks5h'] as const;
export function address(p: Pick<ProxyRow, 'host' | 'port'>) {
  return (p.host.includes(':') ? '[' + p.host + ']' : p.host) + ':' + p.port;
}
export function proxyURL(p: ProxyRow, password: string) {
  const auth = p.username
    ? encodeURIComponent(p.username) + (password ? ':' + encodeURIComponent(password) : '') + '@'
    : '';
  return p.protocol + '://' + auth + address(p);
}
export function parseLines(input: string) {
  const rows: Transfer[] = [],
    seen = new Set<string>();
  let invalid = 0,
    duplicates = 0;
  for (const line of input
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean)) {
    try {
      const match = /^(https?|socks5h?):\/\/(?:([^@/]+)@)?(\[[0-9a-f:.]+\]|[^\s:/?#@]+):(\d+)$/i.exec(line);
      if (!match) throw Error();
      const protocol = match[1]!.toLowerCase() as ProxyRow['protocol'];
      const port = Number(match[4]),
        host = match[3]!.replace(/^\[|\]$/g, '');
      if (port < 1 || port > 65535) throw Error();
      const auth = match[2] || '',
        colon = auth.indexOf(':');
      const username = decodeURIComponent(colon < 0 ? auth : auth.slice(0, colon)),
        password = decodeURIComponent(colon < 0 ? '' : auth.slice(colon + 1));
      const key = JSON.stringify([protocol, host, port, username, password]);
      if (seen.has(key)) {
        duplicates++;
        continue;
      }
      seen.add(key);
      rows.push({
        name: address({ host, port }),
        protocol,
        host,
        port,
        username,
        password,
        status: 'active',
      });
    } catch {
      invalid++;
    }
  }
  return { rows, invalid, duplicates };
}
export const dateField = (unix: number) => (unix ? new Date(unix * 1000).toISOString().slice(0, 10) : '');
export const stamp = (value: string) => (value ? Math.floor(Date.parse(value) / 1000) : 0);
