<script lang="ts">
  import { Search } from "lucide-svelte";
  import { WIKI_ARTICLES, searchWiki, groupWikiArticles, type WikiArticle } from "../lib/wiki";
  import { renderMarkdown } from "../lib/markdown";
  import Dialog from "./Dialog.svelte";
  import VersionStamp from "./VersionStamp.svelte";

  // `articleId` opens the modal directly to a given article (e.g. a chat wiki
  // citation chip). Null = default to the first article.
  let { open = $bindable(false), articleId = null }: { open?: boolean; articleId?: string | null } = $props();

  let query = $state("");
  let selectedId = $state(WIKI_ARTICLES[0].id);

  // Jump to the requested article when the modal is opened with an articleId.
  // Reads only open+articleId, so a later manual topic click won't be re-forced.
  $effect(() => {
    if (open && articleId && WIKI_ARTICLES.some((a) => a.id === articleId)) {
      selectedId = articleId;
    }
  });

  // Filter the title list by the same scorer the model uses; empty query = all.
  let list = $derived<WikiArticle[]>(query.trim() ? searchWiki(query) : WIKI_ARTICLES);
  let groups = $derived(groupWikiArticles(list));
  let selected = $derived(WIKI_ARTICLES.find((a) => a.id === selectedId) ?? WIKI_ARTICLES[0]);

  // Keep the selection valid as the filtered list changes.
  $effect(() => {
    if (list.length && !list.some((a) => a.id === selectedId)) selectedId = list[0].id;
  });
</script>

{#if open}
  <Dialog title="Help" width={62} height={46} bare onclose={() => (open = false)}>
    {#snippet head()}
      <!-- Help is where people look for "About": the version belongs here. -->
      <VersionStamp />
      <span class="truncate text-label text-txtsecondary snug:hidden">The assistant in the playground can answer questions about Quartermaster too</span>
    {/snippet}
    <div class="flex min-h-0 flex-1 snug:flex-col">
      <nav class="flex w-60 shrink-0 flex-col gap-2 pb-3 pl-3.5 snug:max-h-[35%] snug:w-auto snug:pr-3.5" aria-label="Topics">
        <label class="flex min-h-9 items-center gap-2 rounded-xl bg-field px-3">
          <Search size={15} class="shrink-0 text-txtsecondary" />
          <input type="text" placeholder="Search help" aria-label="Search help" bind:value={query} class="min-w-0 flex-1 bg-transparent outline-none placeholder:text-txtsecondary" />
        </label>
        <div class="pretty-scroll min-h-0 flex-1 overflow-y-auto">
          {#each groups as group (group.title)}
            <div class="px-3 pb-1 pt-3 text-label font-semibold">{group.title}</div>
            {#each group.items as a (a.id)}
              <button
                type="button"
                aria-current={a.id === selectedId ? "page" : undefined}
                onclick={() => (selectedId = a.id)}
                class="block w-full rounded-xl px-3 py-1.5 text-left transition-colors {a.id === selectedId ? 'bg-sel font-medium' : 'text-txtsecondary hover:bg-secondary hover:text-txtmain'}">{a.title}</button
              >
            {/each}
          {:else}
            <p class="px-3 py-2 text-label text-txtsecondary">No topic matches.</p>
          {/each}
        </div>
      </nav>
      {#key selected.id}
        <article class="pretty-scroll min-w-0 flex-1 overflow-y-auto px-8 pb-8 pt-1 snug:px-5">
          <h2 class="mb-3 text-xl">{selected.title}</h2>
          <div class="prose prose-sm dark:prose-invert chat-prose max-w-[42rem]">{@html renderMarkdown(selected.body)}</div>
        </article>
      {/key}
    </div>
  </Dialog>
{/if}
