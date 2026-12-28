/* Fleet maintenance planner UI. Talks only to /api on the same loopback
   address. Money arrives as integer minor units and is formatted with string
   arithmetic, never floats. */
(function () {
  "use strict";

  var state = null;
  var asked = 0, suggested = "", replaced = ""; // the fitness expiry this tool last filled in, and what stood there before
  var $ = function (id) { return document.getElementById(id); };

  function el(tag, attrs) {
    var node = document.createElement(tag);
    if (attrs) Object.keys(attrs).forEach(function (k) {
      if (k === "text") node.textContent = attrs[k];
      else if (k === "class") node.className = attrs[k];
      else node.setAttribute(k, attrs[k]);
    });
    for (var i = 2; i < arguments.length; i++) {
      var c = arguments[i];
      if (c == null) continue;
      node.appendChild(typeof c === "string" || typeof c === "number" ? document.createTextNode(String(c)) : c);
    }
    return node;
  }
  function td(text, cls) { return el("td", cls ? { class: cls, text: text } : { text: text }); }

  function group(digits, indian) {
    if (digits.length <= 3) return digits;
    var head = digits.slice(0, -3), tail = digits.slice(-3), step = indian ? 2 : 3, parts = [];
    while (head.length > step) { parts.unshift(head.slice(-step)); head = head.slice(0, -step); }
    parts.unshift(head);
    return parts.join(",") + "," + tail;
  }
  function money(minor, cur) {
    var neg = minor < 0, s = String(Math.abs(minor));
    while (s.length < 3) s = "0" + s;
    var whole = s.slice(0, -2), frac = s.slice(-2);
    return (neg ? "-" : "") + (cur === "PHP" ? "₱" : "₹") + group(whole, cur !== "PHP") + "." + frac;
  }
  function km(n) { return group(String(n), false) + " km"; }
  function tenths(n) { var s = String(n); return (s.length > 1 ? s.slice(0, -1) : "0") + "." + s.slice(-1); }

  function flash(msg, level) {
    var f = $("flash");
    f.textContent = msg; f.dataset.level = level || "ok"; f.hidden = false;
    clearTimeout(flash.t); flash.t = setTimeout(function () { f.hidden = true; }, 6000);
  }

  function api(method, url, body) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) { opts.headers["Content-Type"] = "application/json"; opts.body = JSON.stringify(body); }
    return fetch(url, opts).then(function (r) {
      return r.json().then(function (data) {
        if (!r.ok) throw new Error(data && data.error ? data.error : "request failed (" + r.status + ")");
        return data;
      });
    });
  }
  function fail(err) { flash(err.message || String(err), "bad"); }

  function vehicle(id) { return state.vehicles.find(function (v) { return v.id === id; }); }
  function reg(id) { var v = vehicle(id); return v ? v.regNo : id; }
  function filterId() { return $("vehicle-filter").value; }
  function asOf() { return $("asof").value || state.today; }

  function fillVehicleSelect(sel, withAll) {
    var keep = sel.value;
    sel.textContent = "";
    if (withAll) sel.appendChild(el("option", { value: "", text: "All vehicles" }));
    state.vehicles.forEach(function (v) {
      sel.appendChild(el("option", { value: v.id, text: v.regNo + (v.label ? " · " + v.label : "") }));
    });
    if (keep && vehicle(keep)) sel.value = keep;
    else if (!withAll && filterId()) sel.value = filterId();
  }

  /* ---------- load ---------- */
  function refresh() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      $("data-file").textContent = s.dataFile;
      $("data-file-full").textContent = s.dataFile;
      if (!$("asof").value) $("asof").value = s.today;
      ["r-date", "j-date"].forEach(function (id) { if (!$(id).value) $(id).value = s.today; $(id).max = s.today; });
      fillVehicleSelect($("vehicle-filter"), true);
      ["r-vehicle", "p-vehicle", "s-vehicle", "j-vehicle"].forEach(function (id) { fillVehicleSelect($(id), false); });
      var fixed = s.settings.fitnessValidityMonths;
      $("validity-notice").hidden = !(fixed > 0 && s.vehicles.some(function (v) { return v.market === "IN"; }));
      $("validity-saved").textContent = fixed + " months";
      var p = $("p-preset");
      if (!p.options.length) s.presets.forEach(function (pr) { p.appendChild(el("option", { value: pr.key, text: pr.label + " (" + pr.tasks.length + " tasks)" })); });
      var f = $("settings-form");
      Object.keys(s.settings).forEach(function (k) { if (f.elements[k]) f.elements[k].value = s.settings[k]; });
      renderVehicles(); renderReadings(); renderSchedules(); renderTaskTicks(); renderHistory();
      return Promise.all([loadBoard(), loadFitness(), loadCosts()]);
    }).catch(fail);
  }

  /* ---------- due board ---------- */
  function chip(status) {
    var label = { overdue: "Overdue", due: "Due soon", ok: "OK", unknown: "No data" }[status] || status;
    return el("span", { class: "chip " + status, text: label });
  }
  function count(n, label, cls) { return el("div", { class: "c " + cls }, el("div", { class: "n", text: n }), el("div", { class: "l", text: label })); }

  function loadBoard() {
    var q = "/api/board?asOf=" + encodeURIComponent(asOf()) + (filterId() ? "&vehicle=" + encodeURIComponent(filterId()) : "");
    return api("GET", q).then(function (b) {
      var c = $("due-counts"); c.textContent = "";
      c.appendChild(count(b.counts.overdue, "Overdue", "red"));
      c.appendChild(count(b.counts.due, "Due soon", "amber"));
      c.appendChild(count(b.counts.ok, "Within interval", "green"));
      c.appendChild(count(b.counts.unknown, "No data", "grey"));
      var body = $("due-table").tBodies[0]; body.textContent = "";
      b.rows.forEach(function (r) {
        var last = r.lastDate ? el("span", { class: "d" }, r.lastDate, el("span", { class: "sub2", text: km(r.lastKm) + " · " + r.lastFrom })) : el("span", { text: "—" });
        var tr = el("tr", { class: r.status },
          el("td", null, chip(r.status)), td(r.regNo), el("td", null, r.task, el("span", { class: "sub2", text: r.category || "" })),
          el("td", null, last),
          td(r.nextKm ? group(String(r.nextKm), false) : "—", "num"),
          td(r.kmLeft != null ? group(String(r.kmLeft), false) : "—", "num"),
          td(r.nextDate || "—", "d"), td(r.projectedDate || "—", "d"), td(r.reason, "why"));
        body.appendChild(tr);
      });
      $("due-empty").hidden = b.rows.length > 0;
    });
  }

  /* ---------- fitness ---------- */
  function loadFitness() {
    return api("GET", "/api/fitness?asOf=" + encodeURIComponent(asOf())).then(function (f) {
      var list = $("fitness-list"); list.textContent = "";
      var rows = (f.rows || []).filter(function (r) { return !filterId() || r.vehicleId === filterId(); });
      rows.forEach(function (r) {
        var box = el("div", { class: "fit " + r.status },
          el("h3", null, chip(r.status), r.regNo),
          el("p", { text: (r.expiry ? "Certificate valid to " + r.expiry + ". " : "") + r.reason + "." }));
        if (r.before.length) {
          box.appendChild(el("p", { text: "Get this done before the fitness test:" }));
          var ul = el("ul");
          r.before.forEach(function (d) { ul.appendChild(el("li", { text: d.task + " (" + d.reason + (d.dueBy ? "; due by " + d.dueBy : "") + ")" })); });
          box.appendChild(ul);
        } else {
          box.appendChild(el("p", { text: "No scheduled maintenance falls due before the certificate does." }));
        }
        list.appendChild(box);
      });
      $("fitness-empty").hidden = rows.length > 0;
    });
  }

  /* ---------- vehicles and readings ---------- */
  function renderVehicles() {
    var body = $("vehicle-table").tBodies[0]; body.textContent = "";
    state.vehicles.forEach(function (v) {
      var edit = el("button", { type: "button", text: "Edit" });
      edit.addEventListener("click", function () { editVehicle(v); });
      var del = el("button", { type: "button", class: "danger", text: "Delete" });
      del.addEventListener("click", function () {
        if (!confirm("Delete " + v.regNo + " with all its readings, schedules and service history?")) return;
        api("DELETE", "/api/vehicle?id=" + encodeURIComponent(v.id)).then(function () { flash(v.regNo + " deleted"); refresh(); }).catch(fail);
      });
      body.appendChild(el("tr", null, td(v.regNo), el("td", null, v.label || "—", el("span", { class: "sub2", text: v.kind || "" })),
        td(v.market === "PH" ? "Philippines" : "India"),
        td(v.odometerDate ? group(String(v.odometerKm), false) : "—", "num"), td(v.odometerDate || "—"),
        td(v.kmPerDayTenths ? tenths(v.kmPerDayTenths) : "—", "num"),
        td(v.fitnessRequired ? (v.fitnessExpiry || "not recorded") : "—"),
        el("td", { class: "acts" }, edit, del)));
    });
    $("vehicle-empty").hidden = state.vehicles.length > 0;
  }
  function editVehicle(v) {
    var f = $("vehicle-form");
    f.elements.id.value = v.id; f.elements.regNo.value = v.regNo; f.elements.label.value = v.label || "";
    f.elements.kind.value = v.kind || ""; f.elements.market.value = v.market; f.elements.fitnessExpiry.value = v.fitnessExpiry || "";
    f.elements.firstRegistered.value = v.firstRegistered || ""; f.elements.eRickshaw.checked = !!v.eRickshaw;
    clearSuggestion();
    f.elements.fitnessRequired.checked = !!v.fitnessRequired; f.elements.notes.value = v.notes || "";
    $("vehicle-form-title").textContent = "Edit " + v.regNo;
    f.scrollIntoView({ block: "start" });
  }
  function clearSuggestion() { $("v-fit-issued").value = ""; $("fit-why").textContent = ""; suggested = ""; asked++; }
  function resetVehicle() { clearSuggestion(); $("vehicle-form").reset(); $("vehicle-form").elements.id.value = ""; $("vehicle-form-title").textContent = "Add a vehicle"; }

  function renderReadings() {
    var body = $("reading-table").tBodies[0]; body.textContent = "";
    state.readings.filter(function (r) { return !filterId() || r.vehicleId === filterId(); })
      .sort(function (a, b) { return a.date < b.date ? 1 : a.date > b.date ? -1 : b.km - a.km; })
      .slice(0, 30).forEach(function (r) {
        var del = el("button", { type: "button", class: "danger", text: "Delete" });
        del.addEventListener("click", function () { api("DELETE", "/api/reading?id=" + encodeURIComponent(r.id)).then(refresh).catch(fail); });
        body.appendChild(el("tr", null, td(r.date, "d"), td(reg(r.vehicleId)), td(group(String(r.km), false), "num"), el("td", { class: "acts" }, del)));
      });
  }

  /* ---------- schedules ---------- */
  function renderSchedules() {
    var body = $("schedule-table").tBodies[0]; body.textContent = "";
    var rows = state.schedules.filter(function (s) { return !filterId() || s.vehicleId === filterId(); });
    rows.forEach(function (s) {
      var edit = el("button", { type: "button", text: "Edit" });
      edit.addEventListener("click", function () { editSchedule(s); });
      var del = el("button", { type: "button", class: "danger", text: "Delete" });
      del.addEventListener("click", function () {
        if (!confirm("Delete the schedule \"" + s.task + "\"? Past services keep their record.")) return;
        api("DELETE", "/api/schedule?id=" + encodeURIComponent(s.id)).then(refresh).catch(fail);
      });
      body.appendChild(el("tr", null, td(reg(s.vehicleId)), td(s.task), td(s.everyKm ? group(String(s.everyKm), false) : "—", "num"),
        td(s.everyMonths || "—", "num"), td(s.leadKm, "num"), td(s.leadDays, "num"),
        td(s.baseDate ? s.baseDate + " at " + km(s.baseKm) : "from first reading"), el("td", { class: "acts" }, edit, del)));
    });
    $("schedule-empty").hidden = rows.length > 0;
  }
  function editSchedule(s) {
    var f = $("schedule-form");
    ["id", "vehicleId", "task", "category", "everyKm", "everyMonths", "leadKm", "leadDays", "baseDate"].forEach(function (k) { f.elements[k].value = s[k] == null ? "" : s[k]; });
    f.elements.baseKm.value = s.baseDate ? s.baseKm : "";
    $("schedule-form-title").textContent = "Edit " + s.task;
    f.scrollIntoView({ block: "start" });
  }
  function resetSchedule() { var f = $("schedule-form"); f.reset(); f.elements.id.value = ""; $("schedule-form-title").textContent = "Add a task"; }

  /* ---------- log a service ---------- */
  function renderTaskTicks() {
    var vid = $("j-vehicle").value, box = $("j-tasks"); box.textContent = "";
    var v = vehicle(vid);
    document.querySelectorAll(".pre.cur").forEach(function (n) { n.textContent = v && v.market === "PH" ? "₱" : "₹"; });
    var rows = state.schedules.filter(function (s) { return s.vehicleId === vid; });
    rows.forEach(function (s) {
      box.appendChild(el("label", null, el("input", { type: "checkbox", name: "scheduleIds", value: s.id }),
        el("span", null, s.task, el("span", { class: "sub2", text: [s.everyKm ? km(s.everyKm) : "", s.everyMonths ? s.everyMonths + " months" : ""].filter(Boolean).join(" or ") }))));
    });
    $("j-tasks-empty").hidden = rows.length > 0;
    if (v && v.odometerDate && !$("j-km").value) $("j-km").placeholder = "last read " + v.odometerKm;
  }

  /* ---------- history ---------- */
  function renderHistory() {
    var body = $("history-table").tBodies[0]; body.textContent = "";
    var rows = state.history.filter(function (s) { return !filterId() || s.vehicleId === filterId(); });
    rows.forEach(function (s) {
      var cur = (vehicle(s.vehicleId) || {}).currency;
      var del = el("button", { type: "button", class: "danger", text: "Delete" });
      del.addEventListener("click", function () {
        if (!confirm("Delete this history entry?")) return;
        api("DELETE", "/api/service?id=" + encodeURIComponent(s.id)).then(refresh).catch(fail);
      });
      var work = el("td", null, s.tasks.concat(s.work ? [s.work] : []).join("; "));
      if (s.breakdown) work.appendChild(el("span", { class: "tag brk", text: "breakdown" }));
      if (s.notes) work.appendChild(el("span", { class: "sub2", text: s.notes }));
      body.appendChild(el("tr", null, td(s.date, "d"), td(reg(s.vehicleId)), td(group(String(s.km), false), "num"), work, td(s.workshop || "—"),
        td(money(s.partsMinor, cur), "num"), td(money(s.labourMinor, cur), "num"), td(money(s.partsMinor + s.labourMinor, cur), "num"),
        el("td", { class: "acts" }, del)));
    });
    $("history-empty").hidden = rows.length > 0;
  }

  /* ---------- costs ---------- */
  function loadCosts() {
    var q = "/api/costs?from=" + encodeURIComponent($("c-from").value) + "&to=" + encodeURIComponent($("c-to").value);
    return api("GET", q).then(function (c) {
      var t = $("cost-totals"); t.textContent = "";
      c.totals.forEach(function (x) {
        t.appendChild(count(money(x.totalMinor, x.currency), "Fleet spend " + x.currency, "grey"));
        t.appendChild(count(x.perKmMinor ? money(x.perKmMinor, x.currency) : "—", "Per km " + x.currency, "green"));
        t.appendChild(count(money(x.breakdownMinor, x.currency), "On breakdowns " + x.currency, "red"));
      });
      var body = $("cost-table").tBodies[0]; body.textContent = "";
      c.rows.filter(function (r) { return !filterId() || r.vehicleId === filterId(); }).forEach(function (r) {
        body.appendChild(el("tr", null, el("td", null, r.regNo, el("span", { class: "sub2", text: r.label || "" })),
          td(r.services, "num"), td(money(r.partsMinor, r.currency), "num"), td(money(r.labourMinor, r.currency), "num"),
          td(money(r.totalMinor, r.currency), "num"), td(r.kmRun ? group(String(r.kmRun), false) : "—", "num"),
          td(r.kmRun ? money(r.perKmMinor, r.currency) : "—", "num"), td(r.totalMinor ? r.breakdownPct + "%" : "—", "num")));
      });
    }).catch(fail);
  }

  /* ---------- forms ---------- */
  function num(v) { return v === "" ? 0 : parseInt(v, 10); }

  $("vehicle-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var f = e.target;
    api("PUT", "/api/vehicle", {
      id: f.elements.id.value, regNo: f.elements.regNo.value, label: f.elements.label.value, kind: f.elements.kind.value,
      market: f.elements.market.value, fitnessRequired: f.elements.fitnessRequired.checked,
      fitnessExpiry: f.elements.fitnessExpiry.value, firstRegistered: f.elements.firstRegistered.value,
      eRickshaw: f.elements.eRickshaw.checked, notes: f.elements.notes.value
    }).then(function (v) { flash(v.regNo + " saved"); resetVehicle(); refresh(); }).catch(fail);
  });
  $("vehicle-reset").addEventListener("click", resetVehicle);
  function suggestFitness() {
    // A suggestion made from the old inputs must not outlive them.
    if (suggested && $("v-fit-exp").value === suggested) $("v-fit-exp").value = replaced;
    suggested = ""; $("fit-why").textContent = "";
    var turn = ++asked;
    if (!$("v-fit-issued").value) return;
    api("GET", "/api/suggest-fitness?issued=" + encodeURIComponent($("v-fit-issued").value) +
      "&registered=" + encodeURIComponent($("v-first-reg").value) + "&eRickshaw=" + $("v-erick").checked +
      "&transport=" + ($("v-market").value === "IN" && $("v-fit-req").checked)).then(function (s) {
      if (turn !== asked) return; // the inputs changed again meanwhile
      if (s.expiry) { replaced = $("v-fit-exp").value; $("v-fit-exp").value = suggested = s.expiry; }
      $("fit-why").textContent = s.expiry ? "Suggested expiry " + s.expiry + ": " + s.why.replace(/\.$/, "") + ". Check it against the date printed on the certificate, which always wins." : s.why;
    }).catch(fail);
  }
  ["v-fit-issued", "v-first-reg", "v-erick", "v-market", "v-fit-req"].forEach(function (id) { $(id).addEventListener("change", suggestFitness); });

  $("reading-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var f = e.target;
    api("POST", "/api/reading", { vehicleId: f.elements.vehicleId.value, date: f.elements.date.value, km: num(f.elements.km.value), note: "" })
      .then(function () { flash("Reading saved"); f.elements.km.value = ""; refresh(); }).catch(fail);
  });

  $("preset-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("POST", "/api/preset", { vehicleId: $("p-vehicle").value, preset: $("p-preset").value })
      .then(function (r) { flash(r.added + " tasks added. Check each interval against the owner's manual."); refresh(); }).catch(fail);
  });

  $("schedule-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var f = e.target;
    api("PUT", "/api/schedule", {
      id: f.elements.id.value, vehicleId: f.elements.vehicleId.value, task: f.elements.task.value, category: f.elements.category.value,
      everyKm: num(f.elements.everyKm.value), everyMonths: num(f.elements.everyMonths.value),
      leadKm: num(f.elements.leadKm.value), leadDays: num(f.elements.leadDays.value),
      baseDate: f.elements.baseDate.value, baseKm: num(f.elements.baseKm.value), notes: ""
    }).then(function (s) { flash(s.task + " saved"); resetSchedule(); refresh(); }).catch(fail);
  });
  $("schedule-reset").addEventListener("click", resetSchedule);

  $("service-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var f = e.target;
    var ids = Array.prototype.map.call(f.querySelectorAll("input[name=scheduleIds]:checked"), function (c) { return c.value; });
    api("POST", "/api/service", {
      vehicleId: f.elements.vehicleId.value, date: f.elements.date.value, km: num(f.elements.km.value), scheduleIds: ids,
      work: f.elements.work.value, workshop: f.elements.workshop.value, parts: f.elements.parts.value, labour: f.elements.labour.value,
      breakdown: f.elements.breakdown.checked, notes: f.elements.notes.value
    }).then(function () {
      flash("Service saved to history");
      ["km", "work", "parts", "labour", "notes"].forEach(function (k) { f.elements[k].value = ""; });
      f.elements.breakdown.checked = false;
      refresh();
    }).catch(fail);
  });
  $("j-vehicle").addEventListener("change", renderTaskTicks);

  $("validity-take").addEventListener("click", function () {
    api("PUT", "/api/settings", { fitnessLeadDays: state.settings.fitnessLeadDays, fitnessValidityMonths: 0, forecastWindowDays: state.settings.forecastWindowDays })
      .then(function () { flash("Fitness renewals now follow each vehicle's age. Recorded dates are unchanged."); suggestFitness(); refresh(); }).catch(fail);
  });
  $("settings-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var f = e.target;
    api("PUT", "/api/settings", { fitnessLeadDays: num(f.elements.fitnessLeadDays.value), fitnessValidityMonths: num(f.elements.fitnessValidityMonths.value), forecastWindowDays: num(f.elements.forecastWindowDays.value) })
      .then(function () { flash("Settings saved"); refresh(); }).catch(fail);
  });

  ["c-from", "c-to"].forEach(function (id) { $(id).addEventListener("change", loadCosts); });
  $("asof").addEventListener("change", function () { loadBoard().catch(fail); loadFitness().catch(fail); });
  $("vehicle-filter").addEventListener("change", function () { refresh(); });

  /* ---------- tabs ---------- */
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () {
      document.querySelectorAll("[data-tab]").forEach(function (x) { x.setAttribute("aria-pressed", String(x === b)); });
      document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + b.dataset.tab; });
    });
  });

  refresh();
})();
