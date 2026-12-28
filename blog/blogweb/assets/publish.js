// The time of a scheduled article: the field shows the clock of the reader, and the server gets the exact time. Without this script, the field is in UTC.
const form = document.querySelector("form.publish");
const when = form.elements.when;
if (when) {
  const two = (n) => String(n).padStart(2, "0");
  if (when.dataset.at) {
    const t = new Date(when.dataset.at);
    when.value = `${t.getFullYear()}-${two(t.getMonth() + 1)}-${two(t.getDate())}T${two(t.getHours())}:${two(t.getMinutes())}`;
  }
  form.addEventListener("formdata", (e) => e.formData.set("at", when.value ? new Date(when.value).toISOString() : ""));
}
