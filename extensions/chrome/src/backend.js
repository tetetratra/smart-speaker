export let serverURL;
export function setServer(url) { serverURL = url; }
export function wsURL(path) {
  const url = new URL(path, serverURL);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  return url.toString();
}
