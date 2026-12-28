// The letters go out at an hour of the person, so the site needs their time zone.
const page = document.querySelector("[data-zone]");
const { timeZone } = Intl.DateTimeFormat().resolvedOptions();
if (page && timeZone && timeZone !== page.dataset.zone) {
  fetch("/notifications/settings", { method: "POST", headers: { "X-Part": "1" }, body: new URLSearchParams({ zone: timeZone }) }).catch(() => {});
}
