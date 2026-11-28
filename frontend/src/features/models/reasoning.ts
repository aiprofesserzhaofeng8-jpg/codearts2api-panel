// Shared presentation only; the server owns capability and admission decisions.
export type ReasoningCapability = { controls?: Record<string, { status: string; effort_levels: string[]; disable: string; disable_effort?: string; evidence?: { checked_at: string; kind: string } }> };
export function chatControl(capability?: ReasoningCapability | null) {
    const control = capability?.controls?.chat_completions;
    return control?.status === 'supported' ? control : undefined;
}
