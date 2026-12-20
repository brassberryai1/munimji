export const API_BASE = import.meta.env.VITE_API_BASE_URL || 'http://127.0.0.1:8787';

export function formatINR(paise: number): string {
  const neg = paise < 0;
  const ap = Math.abs(Math.round(paise));
  const rupees = Math.floor(ap / 100);
  const rem = String(ap % 100).padStart(2, '0');
  const s = String(rupees);
  const formatted = s.length > 3
    ? s.slice(0, -3).replace(/\B(?=(\d{2})+(?!\d))/g, ',') + ',' + s.slice(-3)
    : s;
  return `${neg ? '-' : ''}₹${formatted}.${rem}`;
}

export async function apiGet<T>(path: string): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`);
  if (!res.ok) throw new Error(await res.text());
  return res.json() as Promise<T>;
}

export async function apiPost<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  const data = await res.json();
  if (!res.ok) throw new Error(data?.error || JSON.stringify(data));
  return data as T;
}
