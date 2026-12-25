<script lang="ts">
  import { tip } from "../../lib/tooltip";
  import { onMount } from "svelte";
  import { Play, Pause } from "lucide-svelte";
  import { drawDots, ledCanvas, ledGrid, LED, type LedGrid } from "../../lib/ledCanvas";
  import { isDarkMode } from "../../stores/theme";

  // The app's audio player: the clip's real loudness as columns of LED dots, the
  // played part lit. Parent auto-play works via the exported play().
  //
  // The Speech studio's spotlight drives a read-along off this player, which is
  // what the optional hooks are for: `onplayrequest` turns a grid card's play
  // button into "open this take in the spotlight from here" instead of playing
  // in place, `startAt`/`autoplay` let the spotlight pick up where the card was,
  // and `ontime`/`ondecoded` feed the highlight its clock and its pause map.
  let {
    src,
    volume = 1,
    rate = 1,
    label = "",
    wide = false,
    startAt = 0,
    autoplay = false,
    onplayrequest,
    ontime,
    ondecoded,
  }: {
    src: string;
    volume?: number;
    rate?: number;
    label?: string;
    wide?: boolean;
    startAt?: number;
    autoplay?: boolean;
    onplayrequest?: (at: number) => void;
    /** Playback position; 0 again once the clip has ended. */
    ontime?: (t: number) => void;
    ondecoded?: (samples: Float32Array, rate: number) => void;
  } = $props();

  const PITCH = 6;
  const ROWS = 7; // odd: a column grows both ways from the middle row

  let audioEl: HTMLAudioElement | null = $state(null);
  let playing = $state(false);
  let cur = $state(0);
  let dur = $state(0);
  let seeking = $state(false);
  let trackEl: HTMLDivElement | null = $state(null);
  // Plain, not $state: only the canvas reads them.
  let samples: Float32Array | null = null;
  let grid: LedGrid | null = null;
  let heights: number[] = []; // dots above the middle row, per column

  // Parent calls this on the component instance (bind:this) to auto-play.
  export function play() {
    audioEl?.play().catch(() => {});
  }

  export function pause() {
    audioEl?.pause();
  }

  function toggle() {
    if (!audioEl) return;
    if (playing) audioEl.pause();
    else if (onplayrequest) onplayrequest(audioEl.currentTime);
    else audioEl.play().catch(() => {});
  }

  function onMeta() {
    // wav duration is finite; guard NaN/Infinity from odd encodes.
    dur = Number.isFinite(audioEl?.duration ?? NaN) ? audioEl!.duration : 0;
    if (!audioEl) return;
    if (startAt > 0 && startAt < dur) {
      audioEl.currentTime = startAt;
      cur = startAt;
    }
    if (autoplay) audioEl.play().catch(() => {});
  }

  // Keep the element's playback volume in sync with the composer setting.
  $effect(() => {
    if (audioEl) audioEl.volume = Math.min(1, Math.max(0, volume));
  });
  $effect(() => {
    if (audioEl) audioEl.playbackRate = rate;
  });

  // Decode the clip once for its loudness. A browser that cannot decode it
  // leaves a flat line of dots.
  $effect(() => {
    const url = src;
    let cancelled = false;
    (async () => {
      try {
        const buf = await (await fetch(url)).arrayBuffer();
        const AC = window.AudioContext || (window as any).webkitAudioContext;
        const ctx = new AC();
        const audio = await ctx.decodeAudioData(buf);
        ctx.close();
        if (cancelled) return;
        samples = audio.getChannelData(0);
        measure();
        ondecoded?.(audio.getChannelData(0), audio.sampleRate);
      } catch {
        if (!cancelled) samples = null;
      }
    })();
    return () => {
      cancelled = true;
    };
  });

  /** Loudness per dot column, on the canvas as it is now. */
  function measure() {
    if (!grid) return;
    heights = new Array(grid.cols).fill(0);
    if (!samples) return;
    const block = Math.max(1, Math.floor(samples.length / grid.cols));
    // Every 8th sample is plenty for a column of four dots, and a song is long.
    const step = Math.max(1, Math.floor(block / 2048));
    const peaks = heights.map((_, i) => {
      let p = 0;
      for (let j = i * block, end = j + block; j < end; j += step) p = Math.max(p, Math.abs(samples![j] || 0));
      return p;
    });
    const top = Math.max(...peaks, 1e-6);
    heights = peaks.map((p) => Math.round((p / top) * ((ROWS - 1) / 2)));
  }

  let canvas: HTMLCanvasElement;
  onMount(() =>
    ledCanvas(canvas, {
      hz: () => (playing || seeking ? 30 : 15),
      size: (w, h) => {
        grid = ledGrid(w, h, PITCH, 2);
        measure();
      },
      draw: (ctx, w, h) => {
        if (!grid) return;
        // Read the clock itself: timeupdate comes four times a second.
        const at = seeking ? cur : (audioEl?.currentTime ?? 0);
        const edge = dur > 0 ? (at / dur) * grid.cols : 0;
        const ink = $isDarkMode ? LED.dark : LED.light;
        const mid = Math.floor(grid.rows / 2);
        const lit: [number, number][] = [];
        const dim: [number, number][] = [];
        heights.forEach((n, c) => {
          for (let r = -n; r <= n; r++) (c < edge ? lit : dim).push([c, mid + r]);
        });
        ctx.clearRect(0, 0, w, h);
        drawDots(ctx, grid, dim, 1.6, ink.off);
        drawDots(ctx, grid, lit, 2.1, ink.hot);
      },
    }),
  );

  function seekTo(clientX: number) {
    if (!trackEl || !audioEl || dur <= 0) return;
    const r = trackEl.getBoundingClientRect();
    const f = Math.min(1, Math.max(0, (clientX - r.left) / r.width));
    audioEl.currentTime = f * dur;
    cur = f * dur;
    ontime?.(cur);
  }

  function onPointerDown(e: PointerEvent) {
    seeking = true;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    seekTo(e.clientX);
  }
  function onPointerMove(e: PointerEvent) {
    if (seeking) seekTo(e.clientX);
  }
  function onPointerUp() {
    seeking = false;
  }
  function onSeekKey(e: KeyboardEvent) {
    const by = e.key === "ArrowRight" ? 5 : e.key === "ArrowLeft" ? -5 : 0;
    if (!by || !audioEl || dur <= 0) return;
    e.preventDefault();
    audioEl.currentTime = cur = Math.min(dur, Math.max(0, cur + by));
    ontime?.(cur);
  }

  function fmt(s: number): string {
    if (!Number.isFinite(s) || s < 0) s = 0;
    const m = Math.floor(s / 60);
    const sec = Math.floor(s % 60);
    return `${m}:${sec.toString().padStart(2, "0")}`;
  }
</script>

<div class="flex items-center gap-2.5 {wide ? 'w-full' : 'w-80'} max-w-full">
  <audio
    bind:this={audioEl}
    {src}
    onloadedmetadata={onMeta}
    ontimeupdate={() => { if (!seeking) cur = audioEl?.currentTime ?? 0; ontime?.(audioEl?.currentTime ?? 0); }}
    onplay={() => (playing = true)}
    onpause={() => (playing = false)}
    onended={() => { playing = false; cur = 0; ontime?.(0); }}
  ></audio>

  <button
    type="button"
    class="grid h-10 w-10 shrink-0 place-items-center rounded-full bg-primary text-btn-primary-text transition-colors hover:bg-primary-hover"
    onclick={toggle}
    aria-label={playing ? "Pause" : "Play"}
    use:tip={playing ? "Pause" : "Play"}
  >
    {#if playing}
      <Pause class="h-4 w-4" fill="currentColor" />
    {:else}
      <Play class="h-4 w-4 translate-x-px" fill="currentColor" />
    {/if}
  </button>

  <div class="flex min-w-0 flex-1 flex-col">
    <div class="flex items-center gap-3">
      <!-- Click or drag to seek, arrow keys for five seconds. -->
      <div
        bind:this={trackEl}
        class="h-10 min-w-0 flex-1 cursor-pointer touch-none rounded"
        onpointerdown={onPointerDown}
        onpointermove={onPointerMove}
        onpointerup={onPointerUp}
        onkeydown={onSeekKey}
        role="slider"
        tabindex="0"
        aria-label="Position"
        aria-valuemin={0}
        aria-valuemax={Math.round(dur)}
        aria-valuenow={Math.round(cur)}
        aria-valuetext="{fmt(cur)} of {fmt(dur)}"
      >
        <canvas bind:this={canvas} class="block h-full w-full" aria-hidden="true"></canvas>
      </div>
      <span class="shrink-0 whitespace-nowrap text-label tabular-nums text-txtsecondary">{fmt(cur)} of {fmt(dur)}</span>
    </div>
    {#if label}<span class="truncate text-label text-txtsecondary">{label}</span>{/if}
  </div>
</div>
