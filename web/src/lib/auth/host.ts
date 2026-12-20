import type { Host } from './context';
import { messageType } from './session';

export function browserHost(): Host {
  return {
    inFrame: window.self !== window.top,
    go: (url) => window.location.assign(url),
    tellParent: (data) =>
      window.parent.postMessage({ type: messageType, ...data }, window.location.origin),
  };
}
