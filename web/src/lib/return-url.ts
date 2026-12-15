/** Return an absolute URL so navigation uses exactly the origin we checked. */
export function returnUrl(next: string | null, origin: string, fallback: string): string {
  if (next?.startsWith("/")) {
    try {
      const target = new URL(next, origin);
      if (target.origin === origin) return target.href;
    } catch { /* Invalid destinations use the reports page. */ }
  }
  return new URL(fallback, origin).href;
}
