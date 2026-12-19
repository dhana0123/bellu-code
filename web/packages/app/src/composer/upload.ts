import type { FileRef } from "@bellucode/client";
import type { BelluClient } from "../events/provider";
import { classifyFile } from "./logic/attachments";

/** File bytes as base64 (no data-URL prefix). */
export function readBase64(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(reader.error ?? new Error("Could not read the file"));
    reader.onload = () => resolve(String(reader.result).replace(/^data:[^,]*,/, ""));
    reader.readAsDataURL(file);
  });
}

/** Uploads each file to the session and returns the file refs to send with the prompt. Throws on the first failure. */
export async function uploadAll(client: BelluClient, sessionId: string, files: readonly File[]): Promise<FileRef[]> {
  const refs: FileRef[] = [];
  for (const f of files) {
    const mime = f.type || (classifyFile(f) === "text" ? "text/plain" : "application/octet-stream");
    const res = await client.session.upload(sessionId, { name: f.name, mime, data: await readBase64(f) });
    refs.push({ kind: "upload", upload_id: res.id, name: f.name });
  }
  return refs;
}
