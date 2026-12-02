const statusEl = document.querySelector("#status");
const errorEl = document.querySelector("#error");
let timer = 0;
let started = 0;

function ms(n) {
  if (n === undefined || n === null || Number.isNaN(n)) return "0ms";
  return Math.round(n * 10) / 10 + "ms";
}

function show(data) {
  const by = data.by_collector || {};
  const lat = data.latency_ms || {};
  const missing = Array.isArray(data.missing) ? data.missing : [];
  document.querySelector("#sent").textContent = data.sent || 0;
  document.querySelector("#received").textContent = data.received || 0;
  document.querySelector("#missing-count").textContent = missing.length;
  document.querySelector("#duplicates").textContent = data.duplicates || 0;
  document.querySelector("#main").textContent = by.main || 0;
  document.querySelector("#secondary").textContent = by.secondary || 0;
  document.querySelector("#avg").textContent = ms(lat.avg);
  document.querySelector("#p95").textContent = ms(lat.p95);
  document.querySelector("#latency-rest").textContent = "min " + ms(lat.min) + "    max " + ms(lat.max);
  const shown = missing.slice(0, 50);
  let line = shown.length ? shown.join(", ") : "(none)";
  if (missing.length > 50) line += " … " + missing.length + " total";
  document.querySelector("#missing").textContent = line;
  if (data.status === "drained" && started) {
    const sec = Math.max(0, (Date.now() - started) / 1000);
    statusEl.textContent = "status: drained, " + sec.toFixed(1) + "s";
  } else if (data.status === "running") {
    statusEl.textContent = "status: running";
  }
  const verdict = document.querySelector("#verdict");
  verdict.className = "";
  if (data.pass === true) {
    verdict.textContent = "Pass. " + (data.detail || "");
    verdict.className = "pass";
  } else if (data.pass === false) {
    verdict.textContent = "Fail. " + (data.detail || data.error || "");
    verdict.className = "fail";
  } else {
    verdict.textContent = "";
  }
  document.querySelector("#expected").textContent = data.expected || "";
}

async function poll(runID) {
  const resp = await fetch("/api/stats?run_id=" + encodeURIComponent(runID));
  const data = await resp.json();
  show(data);
  if (data.pass === true || data.pass === false) {
    clearInterval(timer);
    timer = 0;
  }
}

const faultChoices = [
  ["none", "none"],
  ["malformed_json", "malformed JSON from app"],
  ["missing_attrs", "missing attributes, dropped at verify"],
  ["bad_timestamp", "bad timestamp from app"],
  ["oversize", "oversize body from app"],
  ["duplicate_id", "duplicate id, counted at sink"],
  ["connection_reset", "connection reset from app"],
  ["bad_signature", "bad signature, rejected at verify"],
  ["bad_in_batch", "bad signature in batch, rejected at verify"],
  ["stall", "stall on sink"],
  ["slow", "slow on sink"],
];
const actionChoices = [
  ["none", "none"],
  ["kill-main", "kill main collector"],
  ["stop-main", "stop main collector"],
  ["start-main", "start main collector"],
  ["kill-secondary", "kill secondary collector"],
  ["stop-secondary", "stop secondary collector"],
  ["start-secondary", "start secondary collector"],
  ["blackhole-main", "blackhole on path to main"],
  ["blackhole-secondary", "blackhole on path to secondary"],
  ["clear-faults", "clear faults on all paths"],
  ["low-bandwidth-main", "low bandwidth on path to main"],
  ["low-bandwidth-secondary", "low bandwidth on path to secondary"],
  ["low-bandwidth-sink", "low bandwidth on path to sink"],
  ["restart-sidecar", "restart sidecar"],
];

function choiceList(choices, selected) {
  return choices
    .map(function (item) {
      const mark = item[0] === selected ? " selected" : "";
      return '<option value="' + item[0] + '"' + mark + ">" + item[1] + "</option>";
    })
    .join("");
}

function addRow(parent, kind, selected) {
  const row = document.createElement("div");
  row.className = "row " + kind;
  if (kind === "problem") {
    row.innerHTML =
      '<label>every <input class="every" type="number" min="0" value="0"></label><label>fault <select class="fault">' +
      choiceList(faultChoices, selected) +
      '</select></label><button type="button" class="remove">remove</button>';
  } else {
    row.innerHTML =
      '<label>after <input class="after" type="number" min="0" value="0"></label><label>action <select class="action">' +
      choiceList(actionChoices, selected) +
      '</select></label><button type="button" class="remove">remove</button>';
  }
  row.querySelector(".remove").addEventListener("click", function () {
    row.remove();
  });
  parent.appendChild(row);
}

document.querySelector("#add-problem").addEventListener("click", function () {
  addRow(document.querySelector("#problems"), "problem", "none");
});
document.querySelector("#add-step").addEventListener("click", function () {
  addRow(document.querySelector("#steps"), "step", "none");
});
addRow(document.querySelector("#problems"), "problem", "none");
addRow(document.querySelector("#steps"), "step", "none");
document.querySelector("#launch").addEventListener("click", function () {
  run("happy");
});

async function run(id) {
  errorEl.textContent = "";
  document.querySelector("#verdict").textContent = "";
  document.querySelector("#expected").textContent = "";
  const injections = [];
  document.querySelectorAll(".problem").forEach(function (row) {
    injections.push({
      every: Number(row.querySelector(".every").value),
      fault: row.querySelector(".fault").value,
    });
  });
  const steps = [];
  document.querySelectorAll(".step").forEach(function (row) {
    steps.push({
      after: Number(row.querySelector(".after").value),
      action: row.querySelector(".action").value,
    });
  });
  const body = {
    count: Number(document.querySelector("#count").value),
    threads: Number(document.querySelector("#threads").value),
    batch: Number(document.querySelector("#batch").value),
    injections: injections,
    steps: steps,
  };
  const resp = await fetch("/api/scenarios/" + id, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const data = await resp.json();
  if (!resp.ok) {
    errorEl.textContent = data.error || "request failed";
    return;
  }
  started = Date.now();
  statusEl.textContent = "status: running";
  if (timer) clearInterval(timer);
  poll(data.run_id);
  timer = setInterval(() => poll(data.run_id), 1000);
}

fetch("/api/scenarios")
  .then((r) => r.json())
  .then((list) => {
    for (const sc of list) {
      const button = document.createElement("button");
      button.type = "button";
      button.textContent = sc.label;
      button.addEventListener("click", () => run(sc.id));
      document.querySelector("#" + sc.group).appendChild(button);
    }
  });
