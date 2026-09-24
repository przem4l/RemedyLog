export const attachAccept = "image/jpeg,image/png,image/webp";
export const attachHint = "Drop a JPEG, PNG or WEBP here";
export const attachRejectMessage = "Only JPEG, PNG and WEBP images are allowed";

export function isAllowedImage(file: File): boolean {
  if (file.type === "image/jpeg" || file.type === "image/png" || file.type === "image/webp") {
    return true;
  }
  return /\.(jpe?g|png|webp)$/i.test(file.name);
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
