type RefreshOptions = { skipCredits?: boolean };
type Refresh = (options?: RefreshOptions) => Promise<void>;
let refreshSnapshot: Refresh | undefined;
export function registerRefresh(callback?: Refresh): void { refreshSnapshot = callback; }
export function refresh(options?: RefreshOptions): Promise<void> { return refreshSnapshot?.(options) ?? Promise.resolve(); }
