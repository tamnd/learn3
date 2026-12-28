const page = document.querySelector("[data-zone]");
const worker = "/notifications/worker.js";
const canPush = "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;

function send(address, values) {
  return fetch(address, { method: "POST", headers: { "X-Part": "1" }, body: new URLSearchParams(values) });
}

// The letters and the push messages wait for an hour of the person, so the site needs their time zone.
const { timeZone } = Intl.DateTimeFormat().resolvedOptions();
if (page && timeZone && timeZone !== page.dataset.zone) {
  send("/notifications/settings", { zone: timeZone }).catch(() => {});
}

async function subscription() {
  const reg = canPush && (await navigator.serviceWorker.getRegistration("/notifications/"));
  return reg ? reg.pushManager.getSubscription() : null;
}

// After a new sign-in, a browser that got push messages before gets them again.
async function keep() {
  const sub = page && page.dataset.push === "off" && (await subscription());
  if (!sub) return false;
  const { ok, status } = await send("/notifications/devices/keep", { endpoint: sub.endpoint });
  if (status === 404) await sub.unsubscribe(); // somebody removed the device
  return ok;
}

const box = document.querySelector("[data-key]");

function show(state) {
  for (const p of box.querySelectorAll("[data-is]")) p.hidden = p.dataset.is !== state;
}

async function state() {
  if (!canPush) return "none";
  if (Notification.permission === "denied") return "blocked";
  return page.dataset.push === "on" && (await subscription()) ? "on" : "off";
}

async function turnOn() {
  const answer = await Notification.requestPermission();
  if (answer !== "granted") return show(answer === "denied" ? "blocked" : "off");
  await navigator.serviceWorker.register(worker);
  const reg = await navigator.serviceWorker.ready;
  // A subscription for another key, as from before the site had a new database, is in the way.
  const old = await reg.pushManager.getSubscription();
  if (old) await old.unsubscribe();
  const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: box.dataset.key });
  const { endpoint, keys } = sub.toJSON();
  const { ok } = await send("/notifications/devices", { endpoint, p256dh: keys.p256dh, auth: keys.auth });
  if (!ok) throw new Error("the site did not take the device");
  location.assign("/notifications/settings?done=device#devices");
}

const kept = keep().catch(() => false);
if (box) {
  if (await kept) location.reload();
  else show(await state().catch(() => "none"));
  box.querySelector("button").addEventListener("click", (e) => {
    e.target.disabled = true;
    turnOn().catch(() => show("failed")).finally(() => { e.target.disabled = false; });
  });
}
