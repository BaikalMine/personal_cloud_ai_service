import { Agent, fetch as undiciFetch } from 'undici';

// The Harness idle watchdog owns the deadline; Ollama can buffer tool arguments.
const dispatcher = new Agent({ bodyTimeout: 0, headersTimeout: 0 });

export function localModelFetch(input, init) {
  return undiciFetch(input, { ...init, dispatcher });
}
