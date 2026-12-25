<script lang="ts">
  import { onMount } from "svelte";
  import { Eye, EyeOff } from "lucide-svelte";
  import LedMark from "../components/LedMark.svelte";
  import { login, signup, anyAccounts } from "../stores/playgroundAuth";

  // Two panes, one component: the fields are identical and the only differences
  // are the endpoint, the confirm box and the copy.
  let mode = $state<"login" | "signup">("login");
  let username = $state("");
  let password = $state("");
  let confirm = $state("");
  let reveal = $state(false);
  let error = $state("");
  let busy = $state(false);

  const signingUp = $derived(mode === "signup");
  const mismatch = $derived(signingUp && confirm.length > 0 && confirm !== password);
  const tooShort = $derived(signingUp && password.length > 0 && password.length < 6);
  const ready = $derived(
    username.trim().length > 0 &&
      password.length > 0 &&
      (!signingUp || (password.length >= 6 && confirm === password)),
  );

  // First launch has no accounts at all, so asking for a password nobody has set
  // is a dead end. Open on the sign-up pane instead. Only flips the default —
  // once the user has touched the switch, whatever they picked stands.
  let touched = $state(false);
  onMount(async () => {
    const any = await anyAccounts();
    if (any === false && !touched) mode = "signup";
  });

  function switchMode(next: "login" | "signup") {
    touched = true;
    mode = next;
    error = "";
    confirm = "";
  }

  async function submit(e: Event) {
    e.preventDefault();
    if (!ready) return;
    busy = true;
    error = "";
    try {
      if (signingUp) await signup(username.trim(), password);
      else await login(username.trim(), password);
    } catch (err) {
      error = err instanceof Error ? err.message : signingUp ? "sign up failed" : "login failed";
    } finally {
      busy = false;
    }
  }
</script>

<div class="flex h-screen overflow-y-auto bg-background p-4">
  <form onsubmit={submit} class="m-auto flex w-80 max-w-full flex-col gap-3">
    <LedMark pitch={5} class="mx-auto h-28 w-28" />
    <h1 class="mt-2 text-center text-[1.375rem] font-semibold tracking-[-0.02em]">{signingUp ? "Create your account" : "Welcome back"}</h1>
    <p class="mb-3 text-center text-sm text-txtsecondary">
      {signingUp ? "It keeps your chats apart from those of other people on this machine." : "Sign in to pick up where you left off."}
    </p>
    <input class="h-11 w-full rounded-xl bg-field px-4 text-sm text-txtmain outline-none placeholder:text-txtsecondary focus-visible:ring-2 focus-visible:ring-primary" placeholder="Username" aria-label="Username" autocomplete="username" bind:value={username} />
    <div class="relative">
      <input
        type={reveal ? "text" : "password"}
        class="h-11 w-full rounded-xl bg-field px-4 text-sm text-txtmain outline-none placeholder:text-txtsecondary focus-visible:ring-2 focus-visible:ring-primary pr-11"
        placeholder="Password"
        aria-label="Password"
        autocomplete={signingUp ? "new-password" : "current-password"}
        bind:value={password}
      />
      <button
        type="button"
        tabindex="-1"
        aria-label={reveal ? "Hide password" : "Show password"}
        title={reveal ? "Hide password" : "Show password"}
        class="icon-btn absolute right-1.5 top-1/2 -translate-y-1/2"
        onclick={() => (reveal = !reveal)}
      >
        {#if reveal}<EyeOff size={16} />{:else}<Eye size={16} />{/if}
      </button>
    </div>
    {#if signingUp}
      <input
        type={reveal ? "text" : "password"}
        class="h-11 w-full rounded-xl bg-field px-4 text-sm text-txtmain outline-none placeholder:text-txtsecondary focus-visible:ring-2 focus-visible:ring-primary"
        placeholder="Password again"
        aria-label="Password again"
        autocomplete="new-password"
        bind:value={confirm}
      />
    {/if}
    {#if tooShort}
      <p class="px-1 text-label text-txtsecondary">Use at least 6 characters.</p>
    {:else if mismatch}
      <p class="px-1 text-label text-error">The passwords are not the same.</p>
    {/if}
    {#if error}
      <p class="px-1 text-label text-error" role="alert">{error}</p>
    {/if}
    <button type="submit" disabled={busy || !ready} class="btn btn--primary mt-1 h-11 w-full justify-center">
      {#if busy}
        {signingUp ? "Creating your account" : "Signing in"}
      {:else}
        {signingUp ? "Create account" : "Sign in"}
      {/if}
    </button>
    <button type="button" class="btn btn--quiet w-full justify-center" onclick={() => switchMode(signingUp ? "login" : "signup")}>
      {signingUp ? "I have an account" : "Create an account"}
    </button>
    <p class="mt-3 text-center text-label text-txtsecondary">
      The account exists only on this machine. Nothing is sent anywhere, and a lost password cannot be recovered.
    </p>
  </form>
</div>
