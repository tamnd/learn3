// This script runs in the browser when a push message comes, also when no page of the site is open.
const icon = "ICON";

self.addEventListener("install", () => self.skipWaiting());

self.addEventListener("push", (e) => {
  const n = e.data.json();
  e.waitUntil(self.registration.showNotification(n.title, { body: n.body || "", tag: n.tag, icon, data: n.url }));
});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  e.waitUntil(open(new URL(e.notification.data, self.location.origin).href));
});

async function open(url) {
  const tabs = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  const tab = tabs.find((t) => t.url === url);
  return tab ? tab.focus() : self.clients.openWindow(url);
}
