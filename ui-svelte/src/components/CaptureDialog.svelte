<script lang="ts">
  import { X } from "lucide-svelte";
  import { decodeBody, parseSSEChat, type SSEChat } from "../lib/captureText";
  import type { ReqRespCapture } from "../lib/types";

  interface Props {
    capture: ReqRespCapture | null;
    open: boolean;
    onclose: () => void;
    // A request that is still running (opened from the status rail's in-flight
    // panel): same viewer, but there is no response yet to show.
    pending?: boolean;
  }

  let { capture, open, onclose, pending = false }: Props = $props();

  let dialogEl: HTMLDialogElement | undefined = $state();

  type BodyTab = "raw" | "pretty" | "chat";
  let reqBodyTab: BodyTab = $state("pretty");
  let respBodyTab: BodyTab = $state("pretty");
  let copiedReq = $state(false);
  let copiedResp = $state(false);

  $effect(() => {
    if (open && dialogEl) {
      dialogEl.showModal();
    } else if (!open && dialogEl) {
      dialogEl.close();
    }
  });

  // Reset tabs when capture changes
  $effect(() => {
    if (capture) {
      const reqCt = getContentType(capture.req_headers);
      const respCt = getContentType(capture.resp_headers);
      reqBodyTab = reqCt.includes("json") ? "pretty" : "raw";
      respBodyTab = respCt.includes("text/event-stream")
        ? "chat"
        : respCt.includes("json")
          ? "pretty"
          : "raw";
    }
  });

  function handleDialogClose() {
    onclose();
  }

  function formatJson(str: string): string {
    try {
      const parsed = JSON.parse(str);
      return JSON.stringify(parsed, null, 2);
    } catch {
      return str;
    }
  }

  function getContentType(
    headers: Record<string, string> | null | undefined,
  ): string {
    if (!headers) return "";
    const ct = headers["Content-Type"] || headers["content-type"] || "";
    return ct.toLowerCase();
  }

  function isImageContentType(contentType: string): boolean {
    return contentType.startsWith("image/");
  }

  function isTextContentType(contentType: string): boolean {
    return (
      contentType.startsWith("text/") ||
      contentType.includes("application/json") ||
      contentType.includes("application/xml") ||
      contentType.includes("application/javascript")
    );
  }

  function getImageDataUrl(body: string, contentType: string): string {
    const mimeType = contentType.split(";")[0].trim();
    return `data:${mimeType};base64,${body}`;
  }

  async function copyToClipboard(text: string, type: "req" | "resp") {
    try {
      await navigator.clipboard.writeText(text);
      if (type === "req") {
        copiedReq = true;
        setTimeout(() => (copiedReq = false), 1500);
      } else {
        copiedResp = true;
        setTimeout(() => (copiedResp = false), 1500);
      }
    } catch {
      // ignore
    }
  }

  function getCopyText(): string {
    if (respBodyTab === "chat") {
      let text = "";
      if (sseChat.reasoning) text += sseChat.reasoning + "\n\n";
      text += sseChat.content;
      return text;
    }
    return displayedResponseBody;
  }

  // Request body derivations
  let requestContentType = $derived(
    capture ? getContentType(capture.req_headers) : "",
  );
  let isRequestJson = $derived(requestContentType.includes("json"));

  let requestBodyRaw = $derived.by(() => {
    if (!capture) return "";
    return decodeBody(capture.req_body);
  });

  let requestBodyPretty = $derived.by(() => {
    if (!isRequestJson) return requestBodyRaw;
    return formatJson(requestBodyRaw);
  });

  let displayedRequestBody = $derived(
    reqBodyTab === "pretty" ? requestBodyPretty : requestBodyRaw,
  );

  // Response body derivations
  let responseContentType = $derived(
    capture ? getContentType(capture.resp_headers) : "",
  );
  let isResponseImage = $derived(isImageContentType(responseContentType));
  let isResponseText = $derived(isTextContentType(responseContentType));
  let isResponseJson = $derived(responseContentType.includes("json"));
  let isSSE = $derived(responseContentType.includes("text/event-stream"));

  let responseBodyRaw = $derived.by(() => {
    if (!capture) return "";
    return decodeBody(capture.resp_body);
  });

  let responseBodyPretty = $derived.by(() => {
    if (!isResponseJson) return responseBodyRaw;
    return formatJson(responseBodyRaw);
  });

  let sseChat = $derived.by(() => {
    if (!isSSE || !responseBodyRaw)
      return { reasoning: "", content: "" } as SSEChat;
    return parseSSEChat(responseBodyRaw);
  });

  let displayedResponseBody = $derived.by(() => {
    if (respBodyTab === "pretty") return responseBodyPretty;
    return responseBodyRaw;
  });
</script>

<dialog
  bind:this={dialogEl}
  onclose={handleDialogClose}
  class="qm-dlg m-auto w-full max-w-[60rem] p-0 backdrop:bg-black/50 [&:not([open])]:!hidden"
>
  {#if capture}
    <div class="qm-dlg-main max-h-[calc(88vh/var(--qm-scale))]">
      <div class="qm-dlg-top">
        <h2 class="qm-dlg-title">{pending ? "Running request" : `Request ${capture.id + 1}`}</h2>
        {#if capture.req_path}<span class="truncate font-mono text-label text-txtsecondary">{capture.req_path}</span>{/if}
        <button type="button" onclick={() => dialogEl?.close()} class="icon-btn ml-auto shrink-0" aria-label="Close"><X size={17} /></button>
      </div>

      <div class="qm-dlg-body pretty-scroll space-y-3">
        <!-- Request headers -->
        <details class="group" open>
          <summary class="cfg-fold font-semibold !text-txtmain">
            Request headers
          </summary>
          <div
            class="mt-1 rounded-2xl bg-field overflow-auto max-h-48 pretty-scroll"
          >
            <table class="w-full border-0 text-label [&_td]:border-0 [&_td:first-child]:w-px [&_td:first-child]:pr-6">
              <tbody>
                {#each Object.entries(capture.req_headers || {}) as [key, value]}
                  <tr class="">
                    <td class="px-3 py-1 font-mono text-txtsecondary whitespace-nowrap align-top"
                      >{key}</td
                    >
                    <td class="px-3 py-1 font-mono break-all">{value}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </details>

        <!-- Request body -->
        <details class="group" open>
          <summary class="cfg-fold font-semibold !text-txtmain">
            Request body
          </summary>
          {#if requestBodyRaw}
            <div class="mt-2 flex items-center justify-between">
              <div class="seg !bg-field">
                {#if isRequestJson}
                  <button
                    aria-pressed={reqBodyTab === "pretty"}
                    onclick={() => (reqBodyTab = "pretty")}>Pretty</button
                  >
                  <button
                    aria-pressed={reqBodyTab === "raw"}
                    onclick={() => (reqBodyTab = "raw")}>Raw</button
                  >
                {/if}
              </div>
              <button
                class="btn btn--sm"
                onclick={() =>
                  copyToClipboard(displayedRequestBody, "req")}
              >
                {#if copiedReq}
                  Copied
                {:else}
                  Copy
                {/if}
              </button>
            </div>
            <div
              class="mt-1 rounded-2xl bg-field overflow-auto max-h-96 pretty-scroll"
            >
              <pre
                class="px-4 py-3 text-label font-mono whitespace-pre-wrap break-all">{displayedRequestBody}</pre>
            </div>
          {:else}
            <div
              class="mt-1 rounded-2xl bg-field overflow-auto max-h-96 pretty-scroll"
            >
              <pre class="px-4 py-3 text-label font-mono whitespace-pre-wrap break-all"
                >(empty)</pre
              >
            </div>
          {/if}
        </details>

        {#if pending}
          <p class="text-sm text-txtsecondary">
            Still running - no response yet. It lands in Activity when it finishes.
          </p>
        {:else}
        <!-- Response headers -->
        <details class="group" open>
          <summary class="cfg-fold font-semibold !text-txtmain">
            Response headers
          </summary>
          <div
            class="mt-1 rounded-2xl bg-field overflow-auto max-h-48 pretty-scroll"
          >
            <table class="w-full border-0 text-label [&_td]:border-0 [&_td:first-child]:w-px [&_td:first-child]:pr-6">
              <tbody>
                {#each Object.entries(capture.resp_headers || {}) as [key, value]}
                  <tr class="">
                    <td class="px-3 py-1 font-mono text-txtsecondary whitespace-nowrap align-top"
                      >{key}</td
                    >
                    <td class="px-3 py-1 font-mono break-all">{value}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </details>

        <!-- Response body -->
        <details class="group" open>
          <summary class="cfg-fold font-semibold !text-txtmain">
            Response body
          </summary>
          {#if capture.resp_thumbs?.length}
            <!-- Image routes keep a thumbnail per result rather than the
                 megabytes of base64 the body carried (capturethumbs.go).
                 The checkerboard shows a cut-out's alpha as alpha. -->
            <div class="mt-1 rounded-2xl bg-field p-3 flex flex-wrap justify-center gap-3">
              {#each capture.resp_thumbs as thumb, i (i)}
                <img
                  src={`data:${thumb.mime};base64,${thumb.data}`}
                  alt="Result {i + 1}"
                  class="thumb-checker max-w-full h-auto rounded"
                />
              {/each}
            </div>
            <p class="mt-1 text-xs text-txtsecondary">Preview, downscaled. The full image is not kept.</p>
          {:else if isResponseImage && capture.resp_body}
            <div
              class="mt-1 rounded-2xl bg-field overflow-auto max-h-96 pretty-scroll"
            >
              <div class="p-3 flex justify-center">
                <img
                  src={getImageDataUrl(capture.resp_body, responseContentType)}
                  alt="Response"
                  class="max-w-full h-auto"
                />
              </div>
            </div>
          {:else if isSSE || isResponseText}
            <div class="mt-2 flex items-center justify-between">
              <div class="seg !bg-field">
                {#if isSSE}
                  <button
                    aria-pressed={respBodyTab === "chat"}
                    onclick={() => (respBodyTab = "chat")}>Chat</button
                  >
                {/if}
                {#if isResponseJson}
                  <button
                    aria-pressed={respBodyTab === "pretty"}
                    onclick={() => (respBodyTab = "pretty")}>Pretty</button
                  >
                {/if}
                {#if isSSE || isResponseJson}
                  <button
                    aria-pressed={respBodyTab === "raw"}
                    onclick={() => (respBodyTab = "raw")}>Raw</button
                  >
                {/if}
              </div>
              <button
                class="btn btn--sm"
                onclick={() => copyToClipboard(getCopyText(), "resp")}
              >
                {#if copiedResp}
                  Copied
                {:else}
                  Copy
                {/if}
              </button>
            </div>
            <div
              class="mt-1 rounded-2xl bg-field overflow-auto max-h-96 pretty-scroll"
            >
              {#if respBodyTab === "chat"}
                <div class="p-3 text-sm space-y-3">
                  {#if sseChat.reasoning}
                    <div>
                      <div
                        class="text-xs font-semibold text-txtsecondary mb-1"
                      >
                        Reasoning
                      </div>
                      <pre
                        class="font-mono whitespace-pre-wrap break-all text-txtsecondary">{sseChat.reasoning}</pre>
                    </div>
                  {/if}
                  {#if sseChat.content}
                    <div>
                      {#if sseChat.reasoning}
                        <div
                          class="text-xs font-semibold text-txtsecondary mb-1"
                        >
                          Response
                        </div>
                      {/if}
                      <pre
                        class="font-mono whitespace-pre-wrap break-all">{sseChat.content}</pre>
                    </div>
                  {/if}
                  {#if !sseChat.reasoning && !sseChat.content}
                    <pre class="font-mono">(empty)</pre>
                  {/if}
                </div>
              {:else}
                <pre
                  class="px-4 py-3 text-label font-mono whitespace-pre-wrap break-all">{displayedResponseBody || "(empty)"}</pre>
              {/if}
            </div>
          {:else if responseBodyRaw}
            <div
              class="mt-1 rounded-2xl bg-field overflow-auto max-h-96 pretty-scroll"
            >
              <div class="p-3 text-sm text-txtsecondary italic">
                (binary data - {responseContentType || "unknown content type"})
              </div>
            </div>
          {:else}
            <div
              class="mt-1 rounded-2xl bg-field overflow-auto max-h-96 pretty-scroll"
            >
              <pre class="px-4 py-3 text-label font-mono">(empty)</pre>
            </div>
          {/if}
        </details>
        {/if}
      </div>

    </div>
  {:else}
    <div class="flex flex-col items-center justify-center p-12">
      <p class="text-lg text-txtsecondary">Capture not found</p>
      <p class="text-sm text-txtsecondary mt-1">The capture may have expired or was never recorded.</p>
      <div class="mt-4">
        <button onclick={() => dialogEl?.close()} class="btn">Close</button>
      </div>
    </div>
  {/if}
</dialog>

<style>
  .thumb-checker {
    background: repeating-conic-gradient(var(--color-secondary) 0% 25%, transparent 0% 50%) 0 0 / 16px 16px;
  }
</style>
