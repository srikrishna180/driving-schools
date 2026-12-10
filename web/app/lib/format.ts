/** One place money is formatted, so a price never renders two ways. */
export const money = (v: number) =>
  v.toLocaleString("en-AU", { style: "currency", currency: "AUD" });

/** A star row for a rating. */
export const stars = (n: number) =>
  "★".repeat(Math.max(0, Math.min(5, n))) + "☆".repeat(5 - Math.max(0, Math.min(5, n)));

export const initial = (name: string) => [...name][0] ?? "?";
