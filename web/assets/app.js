/* Rule 37 ITC tracker — the local interface.
 *
 * Every rule lives in the Go package behind /api; this file draws the answers
 * and works nothing out itself. Amounts arrive in paise and are only formatted
 * here. Everything is built with createElement and textContent: a supplier
 * name is whatever the owner typed and must never become markup. */
(function () {
  "use strict";

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function byId(id) { return document.getElementById(id); }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function flash(msg, level) {
    var b = byId("flash");
    b.textContent = msg || "";
    if (level) b.setAttribute("data-level", level); else b.removeAttribute("data-level");
    b.hidden = !msg;
  }
  function fail(e) { flash(e && e.message ? e.message : String(e), "bad"); }

  function api(method, path, body, raw) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) {
      opt.headers["Content-Type"] = raw ? "text/csv" : "application/json";
      opt.body = raw ? body : JSON.stringify(body);
    }
    return fetch(path, opt).then(function (r) {
      return r.json().then(function (p) {
        if (!r.ok && !(p && p.errors)) throw new Error((p && p.error) || ("the tool returned " + r.status));
        return p;
      });
    });
  }

  /* Indian grouping: 1037288 paise -> "10,372.88". */
  function rs(paise) {
    var neg = paise < 0, p = Math.abs(paise);
    var whole = String(Math.floor(p / 100)), frac = String(p % 100);
    if (frac.length < 2) frac = "0" + frac;
    if (whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3), g = [];
      while (head.length > 2) { g.unshift(head.slice(-2)); head = head.slice(0, -2); }
      if (head) g.unshift(head);
      whole = g.join(",") + "," + tail;
    }
    return (neg ? "-" : "") + whole + "." + frac;
  }
  function total(h) { return h.igst + h.cgst + h.sgst + h.cess; }
  function rupee(p) { var n = Math.abs(p); var r = Math.floor((n + 50) / 100) * 100; return p < 0 ? -r : r; }
  function date(iso) {
    if (!iso) return "—";
    var p = iso.split("-");
    return p[2] + " " + ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"][+p[1] - 1] + " " + p[0];
  }
  function periodLabel(p) {
    var m = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    return p.months === 3 ? m[p.month - 1] + "–" + m[p.month + 1] + " " + p.year : m[p.month - 1] + " " + p.year;
  }
  function td(row, label, text, cls) {
    var c = el("td", cls, text);
    c.setAttribute("data-label", label);
    row.appendChild(c);
    return c;
  }

  var STATUS = {
    "reverse": ["red", "Reverse"],
    "counting": ["amber", "Counting"],
    "reclaimed": ["green", "Re-claimed"],
    "paid-in-time": ["green", "Paid in time"],
    "excluded": ["grey", "Off the clock"],
    "no-credit": ["grey", "No credit taken"]
  };
  var EXCL = { "reverse-charge": "reverse charge", "schedule-i": "Schedule I" };
  var END = { filed: "to the date you filed", due: "to the due date, assuming you file on time", today: "to today — overdue, still growing" };

  var state = null;
  var fixing = null;

  function load() {
    return api("GET", "api/state").then(function (s) { state = s; draw(); }).catch(fail);
  }

  function draw() {
    var rep = state.report;
    byId("data-file").textContent = state.dataFile;
    var banner = byId("draft-banner");
    banner.hidden = !rep.draft;
    banner.textContent = rep.draft ? "DRAFT — settings not yet checked: " + rep.unconfirmed.join(", ") + ". Every figure is a draft and no period can be marked filed until you confirm them under Settings." : "";
    drawClock(rep);
    drawPeriods(rep);
    drawPayments();
    drawCalendar(rep);
    drawSettings();
  }

  function invoiceName(id) {
    var inv = state.report.invoices.filter(function (x) { return x.id === id; })[0];
    return inv ? (inv.supplier || inv.gstin) + " · " + inv.number : id;
  }

  /* ---------- clock ---------- */
  function drawClock(rep) {
    var counts = byId("counts");
    clear(counts);
    var c = el("div", "c");
    c.appendChild(el("div", "n", rep.invoices.length));
    c.appendChild(el("div", "l", "invoices checked"));
    counts.appendChild(c);
    ["reverse", "counting", "reclaimed", "paid-in-time", "excluded"].forEach(function (k) {
      var b = el("div", "c " + STATUS[k][0]);
      b.appendChild(el("div", "n", rep.counts[k] || 0));
      b.appendChild(el("div", "l", STATUS[k][1]));
      counts.appendChild(b);
    });
    var body = byId("clock-table").tBodies[0];
    clear(body);
    byId("clock-empty").hidden = rep.invoices.length > 0;
    rep.invoices.forEach(function (x) {
      var tr = el("tr", x.status === "reverse" ? "hot" : "");
      var st = td(tr, "Status", "");
      st.appendChild(el("span", "chip " + STATUS[x.status][0], STATUS[x.status][1]));
      if (x.exclusion) st.appendChild(el("span", "sub2", EXCL[x.exclusion]));
      var who = td(tr, "Supplier · invoice", "");
      who.appendChild(el("span", "", (x.supplier || "—") + " · " + x.number));
      who.appendChild(el("span", "sub2 mono", x.gstin || "no GSTIN"));
      td(tr, "Invoice date", date(x.date));
      td(tr, "Day 180", date(x.day180));
      var onClock = x.status !== "excluded" && x.status !== "no-credit";
      var days = x.status === "counting" ? String(x.daysLeft) : (onClock && x.daysLeft < 0 ? "passed" : "—");
      td(tr, "Days left", days, "num");
      td(tr, "Unpaid now (₹)", rs(x.unpaid) + " of " + rs(x.value), "num");
      var risk = x.status === "counting" ? total(x.atRisk) : total(x.reversal);
      var rc = td(tr, x.status === "counting" ? "Credit at risk (₹)" : "Credit reversed (₹)", onClock ? rs(risk) : "—", "num");
      if (x.status === "counting") rc.appendChild(el("span", "sub2", "if unpaid on " + date(x.day180)));
      td(tr, "Reversal return", total(x.reversal) || x.status === "counting" ? periodLabel(x.reversalPeriod) + ", due " + date(x.reversalDue) : "—");
      var back = x.reclaims.reduce(function (s, r) { return s + total(r.amount); }, 0);
      var rcl = td(tr, "Re-claimed (₹)", total(x.reversal) ? rs(back) : "—", "num");
      x.reclaims.forEach(function (r) {
        rcl.appendChild(el("span", "sub2", rs(total(r.amount)) + " in " + periodLabel(r.period) + (r.deferred ? " (paid earlier; carried to the reversal's return)" : "")));
      });
      var it = td(tr, "Interest (₹)", "", "num");
      if (!x.interest) it.textContent = "—";
      else if (x.interest.problem) { it.appendChild(el("span", "chip red", "unknown")); it.appendChild(el("span", "sub2", x.interest.problem)); }
      else {
        it.appendChild(el("span", "", rs(total(x.interest.amount))));
        it.appendChild(el("span", "sub2", x.interest.days + " days, " + date(x.interest.start) + " to " + date(x.interest.end) + " (" + END[x.interest.endBasis] + ")"));
      }
      var act = td(tr, "", "", "acts");
      if (x.status === "counting" || x.status === "reverse") {
        var b = el("button", "", "Record payment");
        b.type = "button";
        b.addEventListener("click", function () { show("payments"); byId("pay-invoice").value = x.id; byId("pay-date").focus(); });
        act.appendChild(b);
      }
      var del = el("button", "danger", "Remove");
      del.type = "button";
      del.setAttribute("aria-label", "Remove invoice " + x.number + " from the register");
      del.addEventListener("click", function () {
        if (!confirm("Remove invoice " + x.number + " from the working register? Use this only for an import mistake.")) return;
        api("DELETE", "api/invoice?id=" + encodeURIComponent(x.id)).then(function () { flash("Invoice removed.", "ok"); load(); }).catch(fail);
      });
      act.appendChild(del);
      body.appendChild(tr);
    });
  }

  /* ---------- GSTR-3B ---------- */
  function headsRow(tbody, label, h, rounded) {
    var tr = el("tr", rounded ? "sub" : "");
    td(tr, "Line", label);
    [["IGST", h.igst], ["CGST", h.cgst], ["SGST/UTGST", h.sgst], ["Cess", h.cess], ["Total", total(h)]].forEach(function (p) {
      td(tr, p[0] + " (₹)", rs(rounded ? rupee(p[1]) : p[1]), "num");
    });
    tbody.appendChild(tr);
  }

  function drawPeriods(rep) {
    var box = byId("periods");
    clear(box);
    byId("periods-empty").hidden = rep.periods.length > 0;
    rep.periods.slice().reverse().forEach(function (p) {
      var card = el("article", "period" + (p.changed ? " changed" : "") + (p.overdue ? " overdue" : ""));
      var h = el("h3", "", "GSTR-3B for " + p.label);
      if (rep.draft) h.appendChild(el("span", "stamp", "DRAFT"));
      card.appendChild(h);
      var meta = "Due " + date(p.due) + ". ";
      if (p.filing) meta += "Marked filed on " + date(p.filing.filedOn) + ".";
      else if (p.overdue) meta += "Past its due date and not marked filed: report these lines in the next return you file; interest keeps running until you do.";
      else if (p.open) meta += "This period has not ended yet.";
      else meta += "Not marked filed.";
      card.appendChild(el("p", "meta", meta));
      if (p.changed) {
        var d = p.difference;
        card.appendChild(el("p", "warn-box", "These figures no longer match what you filed. Now minus filed: reversal " + rs(total(d.reversal)) +
          ", re-claim " + rs(total(d.reclaim)) + ", interest " + rs(total(d.interest)) +
          ". A filed GSTR-3B cannot be revised: put the difference right in your next return, with your practitioner. A payment recorded late or an invoice changed after filing causes this."));
      }
      if (p.interestProblems) card.appendChild(el("p", "warn-box", "Interest is unknown for " + p.interestProblems + " reversal(s) in this period — the total below leaves them out. Add the date credit was taken, or choose another basis."));
      var wrap = el("div", "tablewrap");
      wrap.tabIndex = 0;
      wrap.setAttribute("role", "region");
      wrap.setAttribute("aria-label", "Entries for " + p.label);
      var t = el("table", "breakdown stack");
      var thead = el("thead"), hr = el("tr");
      ["Line", "IGST (₹)", "CGST (₹)", "SGST/UTGST (₹)", "Cess (₹)", "Total (₹)"].forEach(function (x, i) { hr.appendChild(el("th", i ? "num" : "", x)); });
      thead.appendChild(hr);
      t.appendChild(thead);
      var tb = el("tbody");
      headsRow(tb, "4(B)(2) ITC reversed — rule 37", p.reversal);
      headsRow(tb, "  rounded to rupee (s.170)", p.reversal, true);
      headsRow(tb, "4(A)(5) ITC re-claimed (also 4(D)(1))", p.reclaim);
      headsRow(tb, "  rounded to rupee (s.170)", p.reclaim, true);
      headsRow(tb, "Interest u/s 50 — indicative", p.interest);
      t.appendChild(tb);
      wrap.appendChild(t);
      card.appendChild(wrap);
      var basis = state.basisLabels[state.settings.basis] + " · " + (state.settings.rateBP / 100) + "% a year · " + (p.interestEstimated ? p.interestEstimated + " interest figure(s) run to a date not yet filed" : "");
      card.appendChild(el("p", "hint", "Interest basis: " + basis));
      var lists = el("p", "hint", "Reversed: " + (p.reversed || []).map(invoiceName).join("; ") + ((p.reclaimed || []).length ? " · Re-claimed: " + p.reclaimed.map(invoiceName).join("; ") : ""));
      card.appendChild(lists);
      card.appendChild(filingControls(p, rep));
      box.appendChild(card);
    });
  }

  function filingControls(p, rep) {
    var f = el("div", "filing");
    if (p.filing) {
      var w = el("button", "btn ghost", "Withdraw the filed mark");
      w.type = "button";
      w.addEventListener("click", function () {
        var why = prompt("Why is the filed mark for " + p.label + " being withdrawn? The original stays in the log.");
        if (!why) return;
        api("POST", "api/filing/withdraw", { period: p.key, reason: why }).then(function () { flash("Filed mark withdrawn.", "ok"); load(); }).catch(fail);
      });
      f.appendChild(w);
      return f;
    }
    if (p.open) return f;
    var id = "filed-" + p.key;
    var lab = el("label", "", "Filed on ");
    lab.htmlFor = id;
    var inp = el("input");
    inp.type = "date";
    inp.id = id;
    var b = el("button", "btn primary", "Mark these lines filed");
    b.type = "button";
    if (rep.draft) { b.disabled = true; b.title = "Confirm every setting first"; }
    b.addEventListener("click", function () {
      api("POST", "api/filing", { period: p.key, filedOn: inp.value }).then(function () { flash(p.label + " marked filed; its figures are frozen for comparison.", "ok"); load(); }).catch(fail);
    });
    f.appendChild(lab);
    f.appendChild(inp);
    f.appendChild(b);
    if (rep.draft) f.appendChild(el("span", "hint", " Confirm every setting first."));
    return f;
  }

  /* ---------- payments ---------- */
  function drawPayments() {
    var sel = byId("pay-invoice"), keep = sel.value;
    while (sel.options.length > 1) sel.remove(1);
    state.report.invoices.forEach(function (x) {
      if (x.status === "excluded" || x.status === "no-credit") return;
      var o = el("option", "", invoiceName(x.id) + " — " + date(x.date) + " — unpaid ₹" + rs(x.unpaid));
      o.value = x.id;
      sel.appendChild(o);
    });
    sel.value = keep;
    var superseded = {}, by = {};
    state.payments.forEach(function (p) { if (p.supersedes) { superseded[p.supersedes] = true; by[p.supersedes] = p.id; } });
    var body = byId("pay-table").tBodies[0];
    clear(body);
    byId("pay-empty").hidden = state.payments.length > 0;
    state.payments.slice().reverse().forEach(function (p) {
      var tr = el("tr", superseded[p.id] ? "gone" : "");
      td(tr, "No.", p.id + (p.supersedes ? " corrects " + p.supersedes : ""));
      td(tr, "Invoice", invoiceName(p.invoice));
      td(tr, "Paid on", date(p.paidOn));
      td(tr, "Amount (₹)", rs(p.amount), "num");
      td(tr, "Reference · note", [p.ref, p.note].filter(Boolean).join(" · ") || "—");
      td(tr, "Recorded", new Date(p.recordedAt).toLocaleString("en-IN"));
      td(tr, "State", superseded[p.id] ? "superseded by " + by[p.id] : (p.amount === 0 ? "voids " + p.supersedes : "stands"));
      var a = td(tr, "", "", "acts");
      if (!superseded[p.id] && p.amount > 0) {
        var b = el("button", "", "Correct");
        b.type = "button";
        b.addEventListener("click", function () { openFix(p); });
        a.appendChild(b);
      }
      body.appendChild(tr);
    });
  }

  function openFix(p) {
    fixing = p;
    byId("fix-title").textContent = "Correct payment " + p.id + " (" + invoiceName(p.invoice) + ")";
    byId("fix-date").value = p.paidOn;
    byId("fix-amount").value = (p.amount / 100).toFixed(2);
    byId("fix-note").value = "";
    byId("fix-form").hidden = false;
    byId("fix-note").focus();
  }

  /* ---------- calendar ---------- */
  function drawCalendar(rep) {
    var ul = byId("calendar");
    clear(ul);
    byId("calendar-empty").hidden = rep.calendar.length > 0;
    rep.calendar.forEach(function (e) {
      var li = el("li", e.kind + (e.past ? " past" : ""));
      li.appendChild(el("span", "when", date(e.date) + (e.past ? " (past)" : "")));
      li.appendChild(el("strong", "", e.title));
      li.appendChild(el("span", "what", e.detail));
      ul.appendChild(li);
    });
  }

  /* ---------- settings ---------- */
  function drawSettings() {
    var s = state.settings;
    byId("set-frequency").value = s.frequency;
    byId("set-dueday").value = s.dueDay;
    byId("set-rate").value = String(s.rateBP / 100);
    ["frequency", "dueDay", "rate", "basis"].forEach(function (k) { byId("ok-" + k).checked = !!s.confirmed[k]; });
    var box = byId("basis-options");
    clear(box);
    ["credit-taken", "day-181", "only-if-late"].forEach(function (k) {
      var lab = el("label", "radio");
      var r = el("input");
      r.type = "radio";
      r.name = "basis";
      r.value = k;
      r.checked = s.basis === k;
      lab.appendChild(r);
      lab.appendChild(document.createTextNode(" " + state.basisLabels[k]));
      box.appendChild(lab);
    });
  }

  /* ---------- tabs ---------- */
  function show(tab) {
    document.querySelectorAll("[data-tab]").forEach(function (b) { b.setAttribute("aria-pressed", String(b.getAttribute("data-tab") === tab)); });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + tab; });
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { flash(""); show(b.getAttribute("data-tab")); });
  });

  /* ---------- forms ---------- */
  byId("pay-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "api/payment", {
      invoice: byId("pay-invoice").value, paidOn: byId("pay-date").value, amount: byId("pay-amount").value,
      ref: byId("pay-ref").value, note: byId("pay-note").value
    }).then(function (p) {
      flash("Payment " + p.id + " of ₹" + rs(p.amount) + " recorded against " + invoiceName(p.invoice) + ".", "ok");
      byId("pay-form").reset();
      load();
    }).catch(fail);
  });
  // A payment date typed for one invoice must not carry over to another.
  byId("pay-invoice").addEventListener("change", function () { byId("pay-date").value = ""; byId("pay-amount").value = ""; });

  byId("fix-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "api/payment", { supersedes: fixing.id, paidOn: byId("fix-date").value, amount: byId("fix-amount").value, note: byId("fix-note").value })
      .then(function (p) { flash("Correction " + p.id + " recorded; " + fixing.id + " is superseded and kept in the log.", "ok"); byId("fix-form").hidden = true; load(); })
      .catch(fail);
  });
  byId("fix-cancel").addEventListener("click", function () { byId("fix-form").hidden = true; });

  byId("import-file").addEventListener("change", function () {
    var f = this.files[0];
    if (!f) return;
    var rd = new FileReader();
    rd.onload = function () { byId("import-text").value = rd.result; };
    rd.onerror = function () { fail(new Error("could not read " + f.name)); };
    rd.readAsText(f);
  });
  byId("import-go").addEventListener("click", function () {
    var text = byId("import-text").value;
    var out = byId("import-result");
    clear(out);
    if (!text.trim()) { fail(new Error("Choose a CSV file or paste one first.")); return; }
    api("POST", "api/import", text, true).then(function (res) {
      if (res.errors && res.errors.length) {
        flash("Nothing was imported: " + res.errors.length + " problem(s) below. Fix them and import the whole file again.", "bad");
        var ul = el("ul", "errors");
        res.errors.forEach(function (e) { ul.appendChild(el("li", "", e)); });
        out.appendChild(ul);
        return;
      }
      flash("Imported " + res.added + " invoice(s) and " + res.payments + " payment(s); " + res.unchanged + " already in the register and unchanged.", "ok");
      if (res.notes.length) {
        var n = el("ul", "notes");
        res.notes.forEach(function (e) { n.appendChild(el("li", "", e)); });
        out.appendChild(n);
      }
      load();
    }).catch(fail);
  });

  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var basis = document.querySelector("input[name=basis]:checked");
    var conf = {};
    ["frequency", "dueDay", "rate", "basis"].forEach(function (k) { conf[k] = byId("ok-" + k).checked; });
    api("PUT", "api/settings", {
      frequency: byId("set-frequency").value, dueDay: parseInt(byId("set-dueday").value, 10) || 0,
      rate: byId("set-rate").value, basis: basis ? basis.value : "", confirmed: conf
    }).then(function () { flash("Settings saved. A figure changed while it was already ticked is now un-ticked: check it and tick it again.", "ok"); load(); }).catch(fail);
  });
  // Switching frequency changes which due day applies: clear it rather than keep the old one.
  byId("set-frequency").addEventListener("change", function () {
    byId("set-dueday").value = this.value === "monthly" ? "20" : "";
    byId("ok-dueDay").checked = false;
  });

  byId("print").addEventListener("click", function () { window.print(); });

  load();
})();
