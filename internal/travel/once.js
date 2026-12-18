// A navigation duplicated into two tabs must still produce only one click.
// Requests live for at most 15 seconds, less than the worker idle timeout.
const used = new Map();
chrome.runtime.onMessage.addListener(({ token, deadline }, sender, reply) => {
  const now = Date.now();
  for (const [key, until] of used) if (until <= now) used.delete(key);
  if (!sender.tab?.active || sender.frameId !== 0 || !token || used.has(token) ||
      !(now < deadline && deadline <= now + 15000)) {
    reply(false);
    return;
  }
  used.set(token, deadline);
  reply(true);
});
