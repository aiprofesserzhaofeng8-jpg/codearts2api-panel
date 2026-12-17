export function channelPrefix(base: string) {
  const input = base.trim();
  if (!/^https:\/\/[^/?#]+(?:\/[a-zA-Z0-9._~-]+)*\/?$/i.test(input) ||
      /\/(?:models|chat\/completions)\/?$/i.test(input) || /\/\.{1,2}(?:\/|$)/.test(input)) return '';
  try {
    const url = new URL(input);
    if (url.port || url.username || url.password || /[@%\\\s]/.test(input)) return '';
    return url.href.replace(/\/$/, '');
  } catch { return ''; }
}
