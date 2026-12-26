import type { SdApiTxt2ImgRequest, SdApiImg2ImgRequest, SdApiResponse, SdApiLora } from "./types";
import { AUTO, splitFar, target } from "./farModels";
import { inferenceHeaders } from "./inferenceAuth";

async function postSd(path: string, request: { model?: string }, signal?: AbortSignal): Promise<SdApiResponse> {
  const to = target(request.model ?? "");
  const response = await fetch(to.at + path, {
    method: "POST",
    headers: inferenceHeaders({ "Content-Type": "application/json" }),
    body: JSON.stringify({ ...request, model: to.model }),
    signal,
  });

  if (!response.ok) {
    throw new Error(await friendlySdError(response));
  }

  return response.json();
}

// friendlySdError turns an upstream failure into a human message. 502/503/504
// mean the sd-server backend is gone (crashed, evicted, or still loading) — the
// raw gateway text is noise to a playground user, so hide it behind a hint.
async function friendlySdError(response: Response): Promise<string> {
  if (response.status === 502 || response.status === 503 || response.status === 504) {
    return "Image model unavailable - it crashed, was evicted, or is still loading. Try again in a moment.";
  }
  const errorText = await response.text().catch(() => "");
  return `Image generation failed (${response.status})${errorText ? `: ${errorText}` : ""}`;
}

export function generateSdImage(request: SdApiTxt2ImgRequest, signal?: AbortSignal): Promise<SdApiResponse> {
  return postSd("/sdapi/v1/txt2img", request, signal);
}

export function generateSdImg2Img(request: SdApiImg2ImgRequest, signal?: AbortSignal): Promise<SdApiResponse> {
  return postSd("/sdapi/v1/img2img", request, signal);
}

export async function fetchSdLoras(
  model: string,
  signal?: AbortSignal
): Promise<SdApiLora[]> {
  // Which adapters there are depends on the machine, and Auto has not chosen one yet.
  if (splitFar(model).machine === AUTO) return [];
  const to = target(model);
  const response = await fetch(
    `${to.at}/sdapi/v1/loras?model=${encodeURIComponent(to.model)}`,
    { headers: inferenceHeaders(), signal }
  );

  if (!response.ok) {
    const errorText = await response.text();
    throw new Error(`SDAPI loras error: ${response.status} - ${errorText}`);
  }

  return response.json();
}
