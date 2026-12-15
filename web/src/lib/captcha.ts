// Client side of the invisible proof-of-work captcha (backend: internal/captcha).
// Finds the number whose SHA-256, with the salt, gives the challenge, then
// returns the solution for the X-Captcha header. Batches of hashes run in
// parallel with crypto.subtle; the page stays responsive.

type Challenge = { algorithm: string; challenge: string; maxnumber: number; salt: string; signature: string };

const hex = (buf: ArrayBuffer) => Array.from(new Uint8Array(buf), (b) => b.toString(16).padStart(2, "0")).join("");

async function digest(text: string): Promise<string> {
  return hex(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)));
}

export async function solveCaptcha(): Promise<string> {
  const res = await fetch("/api/captcha", { credentials: "same-origin", headers: { Accept: "application/json" } });
  if (!res.ok) throw new Error("captcha");
  const c = (await res.json()) as Challenge;
  const batch = 500;
  for (let start = 0; start <= c.maxnumber; start += batch) {
    const ns = Array.from({ length: Math.min(batch, c.maxnumber - start + 1) }, (_, i) => start + i);
    const hashes = await Promise.all(ns.map((n) => digest(c.salt + n)));
    const i = hashes.indexOf(c.challenge);
    if (i !== -1) {
      const solution = { algorithm: c.algorithm, challenge: c.challenge, number: ns[i], salt: c.salt, signature: c.signature };
      return btoa(JSON.stringify(solution));
    }
  }
  throw new Error("captcha");
}
