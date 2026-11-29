export function is1688CollectSupportedUrl(raw: string): boolean {
  try {
    const url = new URL(raw.trim());
    if (url.protocol !== "http:" && url.protocol !== "https:") return false;
    if (url.username || url.password) return false;
    const host = url.hostname.toLowerCase().replace(/\.$/, "");
    if (host !== "detail.1688.com") return false;
    const match = url.pathname.match(/^\/offer\/(\d+)\.html$/i);
    return Boolean(match?.[1] && /[1-9]/.test(match[1]));
  } catch {
    return false;
  }
}
