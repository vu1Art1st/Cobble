/** Minimal line-based LCS diff used by the prompt version editor. */

export interface DiffLine {
  type: "same" | "add" | "del";
  text: string;
}

export function diffLines(before: string, after: string): DiffLine[] {
  const a = before.length === 0 ? [] : before.split("\n");
  const b = after.length === 0 ? [] : after.split("\n");
  const n = a.length;
  const m = b.length;
  // Cap the DP table for very large prompts; beyond the cap fall back to a
  // plain whole-block replace so the page never allocates unbounded memory.
  if (n * m > 4_000_000) {
    return [
      ...a.map(text => ({ type: "del" as const, text })),
      ...b.map(text => ({ type: "add" as const, text })),
    ];
  }
  const table: Uint32Array[] = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
  for (let i = n - 1; i >= 0; i -= 1) {
    for (let j = m - 1; j >= 0; j -= 1) {
      table[i][j] = a[i] === b[j] ? (table[i + 1][j + 1] ?? 0) + 1 : Math.max(table[i + 1][j] ?? 0, table[i][j + 1] ?? 0);
    }
  }
  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (a[i] === b[j]) {
      out.push({ type: "same", text: a[i] });
      i += 1;
      j += 1;
    } else if ((table[i + 1][j] ?? 0) >= (table[i][j + 1] ?? 0)) {
      out.push({ type: "del", text: a[i] });
      i += 1;
    } else {
      out.push({ type: "add", text: b[j] });
      j += 1;
    }
  }
  while (i < n) {
    out.push({ type: "del", text: a[i] });
    i += 1;
  }
  while (j < m) {
    out.push({ type: "add", text: b[j] });
    j += 1;
  }
  return out;
}

export function isDiffEmpty(lines: DiffLine[]): boolean {
  return lines.every(line => line.type === "same");
}
