// Runs app.js against a stand-in page and checks its form behavior.
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");

const source = fs.readFileSync(path.join(__dirname, "../static/js/app.js"), "utf8");

function load(elements, confirmAnswer = true, protocol = "https:") {
  const listeners = {};
  const document = {
    addEventListener: (type, fn) => (listeners[type] ||= []).push(fn),
    getElementById: (id) => elements[id] || null,
  };
  const window = { confirm: () => confirmAnswer, location: { protocol } };
  new Function("document", "navigator", "window", source)(document, {}, window);
  const fire = (type, event) => (listeners[type] || []).forEach((fn) => fn(event));
  fire.cookie = document.cookie;
  return fire;
}

function form(status = "saved", value = "", today = "2030-03-01") {
  const els = { status: { id: "status", value: status }, applied_on: { value, dataset: today ? { today } : {} } };
  const fire = load(els);
  const pick = (s) => {
    els.status.value = s;
    fire("change", { target: els.status });
  };
  return { date: els.applied_on, pick };
}

let f = form();
assert.strictEqual(f.date.value, "", "saved leaves the date blank");
f.pick("applied");
assert.strictEqual(f.date.value, "2030-03-01", "applied fills today");
f.pick("screening");
assert.strictEqual(f.date.value, "2030-03-01", "a later stage keeps it");
f.pick("saved");
assert.strictEqual(f.date.value, "", "back to saved takes the filled date away");

f = form();
f.pick("applied");
f.date.value = "2030-02-20";
f.pick("saved");
assert.strictEqual(f.date.value, "2030-02-20", "a typed date is kept");

f = form("saved", "2030-02-20");
f.pick("applied");
assert.strictEqual(f.date.value, "2030-02-20", "a date already there is not replaced");

assert.strictEqual(form("applied").date.value, "2030-03-01", "a form sent back as applied is filled on load");

f = form("saved", "", "");
f.pick("applied");
assert.strictEqual(f.date.value, "", "no data-today (edit form) means never fill");

// Forms marked data-confirm only submit after a yes.
for (const [answer, confirm, blocked] of [[false, "Delete?", true], [true, "Delete?", false], [false, undefined, false]]) {
  let prevented = false;
  load({}, answer)("submit", { target: { dataset: { confirm } }, preventDefault: () => (prevented = true) });
  assert.strictEqual(prevented, blocked, `confirm=${confirm} answer=${answer}`);
}

// The server reads the browser's zone from a cookie.
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
const cookie = `tz=${zone}; path=/; SameSite=Lax; max-age=31536000`;
assert.strictEqual(load({}).cookie, `${cookie}; Secure`);
assert.strictEqual(load({}, true, "http:").cookie, cookie);
