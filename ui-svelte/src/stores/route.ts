import { writable } from "svelte/store";

export const currentRoute = writable("/");

/** The dashboard settings window. The side menu hosts it; any page may open it. */
export const settingsOpen = writable(false);
