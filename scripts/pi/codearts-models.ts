// Pi owns credential resolution, cancellation and the model registry.
import { readFileSync, existsSync } from "node:fs";
import { join } from "node:path";
import { getAgentDir, type ExtensionAPI } from "@earendil-works/pi-coding-agent";

const levels = ["off", "minimal", "low", "medium", "high", "xhigh", "max"];
const zeroCost = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 };

export default function register(pi: ExtensionAPI) {
  const path = join(getAgentDir(), "models.json");
  if (!existsSync(path)) return;
  const { providers } = JSON.parse(readFileSync(path, "utf8"));
  for (const id of ["codearts-local", "codearts"]) {
    const config = providers?.[id];
    if (config?.api !== "openai-completions" || !config.baseUrl) continue;
    const url = new URL(config.baseUrl);
    if (!["http:", "https:"].includes(url.protocol) || url.username || url.password || url.search || url.hash) continue;
    const base = url.href.replace(/\/+$/, "");
    const local = new Map<string, any>((config.models ?? []).map((m: any) => [m.id, m]));
    const defaults = { provider: id, api: config.api, baseUrl: config.baseUrl, cost: zeroCost,
      input: ["text"], reasoning: false };
    let latest = [...local.values()].map(m => ({ ...defaults, name: m.id, ...m,
      compat: { ...config.compat, ...m.compat } }));

    const notified = new Set<string>();
    pi.on("model_select", (event, ctx) => {
      if (!ctx.hasUI || event.model.provider !== id || local.has(event.model.id) || notified.has(event.model.id)) return;
      notified.add(event.model.id);
      ctx.ui.notify(id === "codearts-local"
        ? "此模型已在线发现。运行 connect-client.py pi --sync-models，再用 /reload 应用该模型的压缩参数。"
        : "此模型已在线发现。用隔离启动器选择该模型，可同时加载它的压缩参数。", "info");
    });

    pi.registerProvider(id, {
      refreshModels: async ctx => {
        if (!ctx.allowNetwork) return latest;
        if (ctx.baseUrl?.replace(/\/+$/, "") !== base || ctx.credential?.type !== "api_key" || !ctx.credential.key)
          throw new Error("CodeArts model discovery requires this provider's configured URL and API key");
        const response = await fetch(base + "/models", {
          headers: { Authorization: "Bearer " + ctx.credential.key }, redirect: "error",
          signal: AbortSignal.any([ctx.signal, AbortSignal.timeout(15000)]),
        });
        if (!response.ok) throw new Error("CodeArts model discovery HTTP " + response.status);
        const { data } = await response.json();
        if (!Array.isArray(data)) throw new Error("Invalid CodeArts catalog");
        const next = [];
        const seen = new Set();
        for (const row of data) {
          if (typeof row?.id !== "string" || !row.id || seen.has(row.id)) throw new Error("Invalid CodeArts model ID");
          seen.add(row.id);
          const old = local.get(row.id);
          const profile = row.client_profile ?? {};
          const compatibility = row.client_compatibility ?? profile.client_compatibility;
          if (compatibility?.exportable === false && compatibility.status !== "missing_limits") continue;
          const contextWindow = old?.contextWindow ?? profile.context_window;
          const preferred = old?.maxTokens ?? profile.max_output_tokens;
          const limit = row.codearts?.max_output;
          const maxTokens = Number.isInteger(limit) && limit > 0 ? Math.min(preferred, limit) : preferred;
          if (!Number.isInteger(contextWindow) || !Number.isInteger(maxTokens) || maxTokens <= 0 || contextWindow <= maxTokens) continue;
          const m = { ...defaults, id: row.id, name: row.id, ...old, contextWindow, maxTokens,
            input: row.input_modalities ?? profile.input_modalities ?? (row.provider === "unified" ? ["text"] : old?.input ?? ["text"]),
            compat: { ...config.compat, ...old?.compat } };
          const policy = row.reasoning_control ?? profile.reasoning_control;
          const control = policy?.capability?.controls?.chat_completions;
          const generated = old?._codeartsReasoning;
          const manual = old && (old.reasoning !== generated?.reasoning ||
            JSON.stringify(old.thinkingLevelMap) !== JSON.stringify(generated?.thinkingLevelMap) ||
            old.compat?.supportsReasoningEffort !== generated?.supportsReasoningEffort);
          if (!manual) {
            m.reasoning = policy?.version === 1 && ((policy.mode === "validated" && control?.status === "supported") || control?.status === "declared") && !!control.effort_levels?.length;
            delete m.thinkingLevelMap;
            delete m.compat.supportsReasoningEffort;
            if (m.reasoning) {
              m.compat.supportsReasoningEffort = true;
              m.thinkingLevelMap = Object.fromEntries(levels.map(level => [level, level === "off" && control.disable_effort === "none"
                ? "none" : control.effort_levels.includes(level) ? level : null]));
            }
          }
          next.push(m);
        }
        ctx.signal.throwIfAborted();
        latest = next;
        return latest;
      },
    });
  }
}
