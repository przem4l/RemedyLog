export const attachAccept = "image/jpeg,image/png,image/webp";
export const attachHint = "Drop or choose a JPEG, PNG or WEBP";
export const attachRejectMessage = "Only JPEG, PNG and WEBP images are allowed";

// Extensions the API keeps or renames to the sniffed type (imageExts in
// backend-core/cmd/api/upload_policy.go); any other extension is 415.
const imageExtensions = new Set([".jpg", ".jpeg", ".jpe", ".png", ".webp", ".gif", ".bmp"]);
// Extensions that name an accepted type, for files the browser gives no MIME.
const acceptedExtensions = new Set([".jpg", ".jpeg", ".jpe", ".png", ".webp"]);
const acceptedTypes = new Set(["image/jpeg", "image/png", "image/webp"]);

/** Lowercased extension as the API sees it (sanitizeUploadFileName, path.Ext), or "". */
export function uploadExtension(name: string): string {
  const base = name.slice(Math.max(name.lastIndexOf("/"), name.lastIndexOf("\\")) + 1);
  const trimmed = base.replace(/^[\s.]+|[\s.]+$/g, "");
  const dot = trimmed.lastIndexOf(".");
  return dot < 0 ? "" : trimmed.slice(dot).toLowerCase();
}

/**
 * Client-side guess at what the API accepts. The API decides by the file's
 * bytes; here the name's extension must be absent or an image one, and the
 * MIME type (or, without it, the extension) must be JPEG, PNG or WEBP.
 */
export function isAllowedImage(file: File): boolean {
  const ext = uploadExtension(file.name);
  if (ext !== "" && !imageExtensions.has(ext)) {
    return false;
  }
  return acceptedTypes.has(file.type) || acceptedExtensions.has(ext);
}

export function takeAllowedImages(files: FileList | File[]): {
  allowed: File[];
  rejected: boolean;
} {
  const allowed: File[] = [];
  let rejected = false;
  for (const file of Array.from(files)) {
    if (isAllowedImage(file)) {
      allowed.push(file);
    } else {
      rejected = true;
    }
  }
  return { allowed, rejected };
}

export function createTicketFlash(assigned: boolean, attachFailed: number): string {
  const created = assigned ? "Assigned automatically." : "In queue.";
  if (attachFailed <= 0) {
    return created;
  }
  if (attachFailed === 1) {
    return `${created} Couldn't attach a file.`;
  }
  return `${created} Couldn't attach ${attachFailed} files.`;
}

export async function uploadAfterCreate(
  files: File[],
  upload: (file: File) => Promise<unknown>,
): Promise<number> {
  let failed = 0;
  for (const file of files) {
    try {
      await upload(file);
    } catch {
      failed += 1;
    }
  }
  return failed;
}
