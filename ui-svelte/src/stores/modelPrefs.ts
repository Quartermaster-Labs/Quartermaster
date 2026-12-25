// Choices about the model lists. One store each: two persistentStores on one key
// do not see each other's writes until a reload.
import { persistentStore } from "./persistent";

/** Pinned models, by row key (the model, not one quant or variant of it). */
export const favorites = persistentStore<string[]>("modelsFavorites", []);
export const showUnlisted = persistentStore<boolean>("showUnlisted", true);
export const showIdorName = persistentStore<"id" | "name">("showIdorName", "name");

export function toggleFavorite(key: string): void {
  favorites.update((f) => (f.includes(key) ? f.filter((k) => k !== key) : [...f, key]));
}
