// "Takes 14.4 GB. It fits beside X." One sentence on what loading a model will do.
import { gbText } from "./cards";

export interface FitInput {
  needGB: number;
  /** Per card. */
  totalGB: readonly number[];
  freeGB: readonly number[];
  /** Titles of the models that are up. */
  running: readonly string[];
}

export function fitText({ needGB, totalGB, freeGB, running }: FitInput): string {
  if (needGB <= 0 || !totalGB.length) return "";
  const sum = (a: readonly number[]) => a.reduce((x, y) => x + y, 0);
  const takes = `Takes ${gbText(needGB)}.`;
  if (needGB > sum(totalGB)) return `${takes} That is more than the ${totalGB.length > 1 ? "cards hold" : "card holds"}, so it will be slow.`;
  const fits = needGB <= sum(freeGB);
  if (!running.length) return fits ? `${takes} It fits.` : `${takes} Other programs are using part of that memory now.`;
  const names = running.length > 2 ? `the ${running.length} running models` : running.join(" and ");
  if (fits) return `${takes} It fits beside ${names}.`;
  return `${takes} There is no room for it beside ${names}, so ${running.length > 1 ? "something" : "that"} is unloaded first.`;
}
