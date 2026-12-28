// The form of a meeting knows the names of the time zones, and takes the one of the browser for the first meeting of a group.
const zone = document.getElementById("zone");
const own = Intl.DateTimeFormat().resolvedOptions().timeZone;
if (zone && own && "guess" in zone.dataset) zone.value = own;
const names = Intl.supportedValuesOf?.("timeZone") ?? [];
document.getElementById("zones")?.append(...names.map((name) => Object.assign(document.createElement("option"), { value: name })));
