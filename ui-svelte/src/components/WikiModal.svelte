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
  <Dialog title="Help" width={62} height={46} sideWidth={16.5} bare onclose={() => (open = false)}>
    {#snippet head()}
      <!-- Help is where people look for "About": the version belongs here. -->
      <VersionStamp class="!font-normal" />
    {/snippet}
    {#snippet side()}
      <label class="mx-3 mb-1 flex min-h-9 flex-none items-center gap-2 rounded-xl bg-field px-3">
        <Search size={15} class="shrink-0 text-txtsecondary" />
        <input type="text" placeholder="Search help" aria-label="Search help" bind:value={query} class="min-w-0 flex-1 bg-transparent outline-none placeholder:text-txtsecondary" />
      </label>
      <div class="qm-side-list pretty-scroll">
        <div>
          {#each groups as group (group.title)}
            <div class="px-3 pb-1 pt-3 text-label font-semibold">{group.title}</div>
            {#each group.items as a (a.id)}
              <button type="button" class="qm-side-row" aria-current={a.id === selectedId ? "page" : undefined} onclick={() => (selectedId = a.id)}>{a.title}</button>
            {/each}
          {:else}
            <p class="px-3 py-2 text-label text-txtsecondary">No topic matches.</p>
          {/each}
          <p class="px-3 pt-4 text-label text-txtsecondary">The assistant in the playground can answer questions about Quartermaster too.</p>
        </div>
      </div>
    {/snippet}
    {#key selected.id}
      <article class="pretty-scroll min-h-0 min-w-0 flex-1 overflow-y-auto pb-8 pl-8 pr-14 pt-4 snug:px-5">
        <h2 class="mb-3 text-xl">{selected.title}</h2>
        <div class="prose prose-sm dark:prose-invert chat-prose max-w-[42rem]">{@html renderMarkdown(selected.body)}</div>
      </article>
    {/key}
  </Dialog>
{/if}
