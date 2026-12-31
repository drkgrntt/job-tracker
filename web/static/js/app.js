// Tells the server where this browser is, so "today" and times are local.
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
if (zone) {
  const secure = window.location.protocol === "https:" ? "; Secure" : "";
  document.cookie = `tz=${zone}; path=/; SameSite=Lax; max-age=31536000${secure}`;
}

// The worker makes the app installable and shows a page when offline.
if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/static/sw.js", { scope: "/" });
}

// Copy buttons put the raw text in data-copy, so markdown is copied as written.
document.addEventListener("click", (event) => {
  const button = event.target.closest("[data-copy]");
  if (!button || !navigator.clipboard) return;
  navigator.clipboard.writeText(button.dataset.copy).then(() => {
    const label = button.textContent;
    button.textContent = "Copied";
    setTimeout(() => { button.textContent = label; }, 1500);
  });
});

// A new application marked "applied" was applied for today unless another date
// is typed. Only the new form has data-today. Going back to "saved" removes a
// date filled in here.
function defaultAppliedOn() {
  const status = document.getElementById("status");
  const date = document.getElementById("applied_on");
  if (!status || !date || !date.dataset.today) return;
  if (status.value === "applied" && !date.value) {
    date.value = date.dataset.today;
    date.dataset.filled = "1";
  } else if (status.value === "saved" && date.dataset.filled) {
    if (date.value === date.dataset.today) date.value = "";
    delete date.dataset.filled;
  }
}
document.addEventListener("change", (event) => {
  if (event.target.id === "status") defaultAppliedOn();
});
defaultAppliedOn();

// Forms marked data-confirm ask before they submit.
document.addEventListener("submit", (event) => {
  const question = event.target.dataset.confirm;
  if (question && !window.confirm(question)) event.preventDefault();
});
