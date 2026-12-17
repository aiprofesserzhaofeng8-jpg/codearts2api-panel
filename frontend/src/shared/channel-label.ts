import { serverState } from './read-model';

// Names aid selection, while the immutable source ID remains the option value.
export function channelLabel(id: string): string {
  if (!id.startsWith('custom/')) return id;
  const [, scope, ...model] = id.split('/');
  const channel = serverState.data?.accounts.find(a => a.provider === 'custom' && a.id === scope);
  if (!channel?.channel_base_url) return id;
  return [channel.name, model.join('/'), new URL(channel.channel_base_url).host, scope?.slice(-6)].join(' · ');
}
