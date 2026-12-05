// Client-side mirror of autogen.ParseEnvText's line rule, so a typo is flagged
// while typing instead of only as a 400 on save. The server stays the authority.
const nameRe = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** One message per line that is not NAME=VALUE (blank and #comment lines are
 *  fine, and the variant sentinel "none" is accepted). */
export function envTextIssues(text: string | undefined): string[] {
  if (!text || text.trim().toLowerCase() === "none") return [];
  const out: string[] = [];
  text.split(/\r?\n/).forEach((raw, i) => {
    const line = raw.trim();
    if (!line || line.startsWith("#")) return;
    const eq = line.indexOf("=");
    if (eq < 0 || !nameRe.test(line.slice(0, eq).trim())) {
      out.push(`line ${i + 1}: "${line}" is not NAME=VALUE`);
    }
  });
  return out;
}
