/**
 * The bridge the Bellu Code desktop app (Electron) exposes as window.belluDesktop.
 * In a browser it is undefined and every caller keeps its browser behaviour.
 * Keep in sync with desktop/src/shared/bridge.ts.
 */
export interface BelluDesktop {
  readonly platform: "darwin" | "win32" | "linux";
  readonly version: string;
  openDirectory(): Promise<string | null>;
  openExternal(url: string): Promise<void>;
  showItemInFolder(path: string): Promise<void>;
  onUpdateStatus(cb: (status: { state: string; version?: string; message?: string }) => void): () => void;
  installUpdate(): Promise<void>;
  onOpenProject(cb: (path: string) => void): () => void;
}

export function desktop(): BelluDesktop | undefined {
  return (globalThis as { belluDesktop?: BelluDesktop }).belluDesktop;
}
