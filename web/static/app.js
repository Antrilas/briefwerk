"use strict";

const $ = (id) => document.getElementById(id);
let currentURL = null;

async function init() {
  const [sample, version] = await Promise.all([
    fetch("api/sample").then((r) => r.json()),
    fetch("api/version").then((r) => r.json()),
  ]);
  $("json").value = JSON.stringify(sample, null, 2);
  $("version").textContent = `v${version.briefwerk} · ${version.typst}`;
  render(false);
}

async function render(download) {
  const mode = document.querySelector('input[name="mode"]:checked').value;
  const err = $("error");
  err.hidden = true;
  let body;
  try {
    body = JSON.stringify(JSON.parse($("json").value));
  } catch (e) {
    showError("JSON ungültig: " + e.message);
    return;
  }
  setBusy(true);
  try {
    const res = await fetch(`api/render?mode=${mode}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body,
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({ error: res.statusText }));
      showError(data.error);
      return;
    }
    const blob = await res.blob();
    if (currentURL) URL.revokeObjectURL(currentURL);
    currentURL = URL.createObjectURL(blob);
    if (download) {
      const name = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") || "");
      const a = document.createElement("a");
      a.href = currentURL;
      a.download = name ? name[1] : "brief.pdf";
      a.click();
    } else {
      $("pdf").src = currentURL;
    }
  } catch (e) {
    showError(e.message);
  } finally {
    setBusy(false);
  }
}

function showError(msg) {
  $("error").textContent = msg;
  $("error").hidden = false;
}

function setBusy(busy) {
  $("render").disabled = busy;
  $("download").disabled = busy;
}

$("render").addEventListener("click", () => render(false));
$("download").addEventListener("click", () => render(true));
$("json").addEventListener("keydown", (e) => {
  if ((e.ctrlKey || e.metaKey) && e.key === "Enter") render(false);
});
init().catch((e) => showError(e.message));
