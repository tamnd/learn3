// The form of a meeting takes the time zone of the browser for the first meeting of a group.
const zone = document.getElementById("zone");
const own = Intl.DateTimeFormat().resolvedOptions().timeZone;
if (zone && own && "guess" in zone.dataset) zone.value = own;
