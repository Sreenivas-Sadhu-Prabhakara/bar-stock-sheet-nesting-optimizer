/* Bar-Stock & Sheet Nesting Optimizer — the local interface.
 *
 * Every calculation lives in the Go package behind /api: this file collects
 * the tables, sends them, and draws the answer. Money travels as whole minor
 * units (paise or centavos) and is converted to and from text by string
 * handling, never by floating-point arithmetic.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * part name is whatever the owner typed and goes into the page as text. */
(function () {
  "use strict";

  var SVGNS = "http://www.w3.org/2000/svg";
  var job = null;

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function svg(tag, attrs) {
    var node = document.createElementNS(SVGNS, tag);
    Object.keys(attrs || {}).forEach(function (k) { node.setAttribute(k, attrs[k]); });
    return node;
  }
  function byId(id) { return document.getElementById(id); }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function api(method, path, body, raw) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) {
      opts.body = raw ? body : JSON.stringify(body);
      opts.headers["Content-Type"] = raw ? "text/csv" : "application/json";
    }
    return fetch(path, opts).then(function (res) {
      return res.json().then(function (data) {
        if (!res.ok) throw new Error(data && data.error ? data.error : "request failed (" + res.status + ")");
        return data;
      });
    });
  }

  /* Money: "1,450.5" -> 145050 and back, by string handling only. */
  function toMinor(text) {
    var s = String(text || "").replace(/[₹₱,\s]/g, "");
    if (s === "") return 0;
    if (!/^\d*(\.\d{0,2})?$/.test(s)) throw new Error("\"" + text + "\" is not a price: use digits and at most two decimals");
    var parts = s.split(".");
    var whole = parts[0] || "0";
    var frac = ((parts[1] || "") + "00").slice(0, 2);
    return parseInt(whole, 10) * 100 + parseInt(frac, 10);
  }
  function plainMoney(minor) {
    var s = String(Math.abs(minor));
    while (s.length < 3) s = "0" + s;
    return (minor < 0 ? "-" : "") + s.slice(0, -2) + "." + s.slice(-2);
  }
  function money(minor) {
    var sym = job && job.currency === "PHP" ? "₱" : "₹";
    var s = plainMoney(minor);
    var neg = s.charAt(0) === "-";
    if (neg) s = s.slice(1);
    var whole = s.slice(0, -3), frac = s.slice(-3);
    // Indian grouping for rupees (12,34,567), thousands for pesos.
    if (sym === "₹" && whole.length > 3) {
      var last3 = whole.slice(-3), rest = whole.slice(0, -3);
      whole = rest.replace(/\B(?=(\d{2})+(?!\d))/g, ",") + "," + last3;
    } else {
      whole = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    }
    return (neg ? "-" : "") + sym + whole + frac;
  }
  function pct(bp) { return (bp / 100).toFixed(2) + "%"; } // display only, never money
  function mm(n) { return n.toLocaleString("en-US") + " mm"; }
  function intOf(input, what) {
    var v = input.value.trim();
    if (!/^\d+$/.test(v)) throw new Error(what + " must be a whole number");
    return parseInt(v, 10);
  }

  /* ---------- tables ---------- */

  var columns = {
    "bar-stock": [["name", "text"], ["length", "int"], ["qty", "int"], ["cost", "money"]],
    "bar-parts": [["name", "text"], ["length", "int"], ["qty", "int"]],
    "sheet-stock": [["name", "text"], ["width", "int"], ["height", "int"], ["qty", "int"], ["cost", "money"]],
    "sheet-parts": [["name", "text"], ["width", "int"], ["height", "int"], ["qty", "int"], ["rotate", "bool"]]
  };
  var blanks = {
    "bar-stock": { name: "", length: 6000, qty: 0, cost: 0 },
    "bar-parts": { name: "", length: 1000, qty: 1 },
    "sheet-stock": { name: "", width: 2500, height: 1250, qty: 0, cost: 0 },
    "sheet-parts": { name: "", width: 300, height: 200, qty: 1, rotate: true }
  };
  var labels = { name: "Name", length: "Length in mm", width: "Width in mm", height: "Height in mm", qty: "Quantity", cost: "Price", rotate: "May be turned 90 degrees" };

  function addRow(tableId, row) {
    var tbody = byId(tableId).tBodies[0];
    var tr = el("tr");
    columns[tableId].forEach(function (col) {
      var key = col[0], kind = col[1];
      var td = el("td", kind === "text" ? "" : kind === "bool" ? "w-chk" : "w-num");
      var input = el("input");
      input.setAttribute("aria-label", labels[key]);
      input.dataset.key = key;
      input.dataset.kind = kind;
      if (kind === "bool") {
        input.type = "checkbox";
        input.checked = !!row[key];
      } else if (kind === "int") {
        input.type = "number"; input.min = "0"; input.step = "1";
        input.value = row[key];
      } else if (kind === "money") {
        input.type = "text"; input.className = "money"; input.inputMode = "decimal";
        input.value = plainMoney(row[key] || 0);
      } else {
        input.type = "text"; input.maxLength = 80;
        input.value = row[key] || "";
      }
      td.appendChild(input);
      tr.appendChild(td);
    });
    var td = el("td", "w-del");
    var del = el("button", "del", "×");
    del.type = "button";
    del.setAttribute("aria-label", "Remove this row");
    del.addEventListener("click", function () { tr.remove(); });
    td.appendChild(del);
    tr.appendChild(td);
    tbody.appendChild(tr);
  }

  function fillTable(tableId, rows) {
    clear(byId(tableId).tBodies[0]);
    rows.forEach(function (r) { addRow(tableId, r); });
  }

  function readTable(tableId, what) {
    var out = [];
    Array.prototype.forEach.call(byId(tableId).tBodies[0].rows, function (tr, i) {
      var row = {};
      tr.querySelectorAll("input").forEach(function (input) {
        var key = input.dataset.key, kind = input.dataset.kind, where = what + " row " + (i + 1) + ": " + labels[key].toLowerCase();
        if (kind === "bool") row[key] = input.checked;
        else if (kind === "int") row[key] = intOf(input, where);
        else if (kind === "money") {
          try { row[key] = toMinor(input.value); } catch (e) { throw new Error(what + " row " + (i + 1) + ": " + e.message); }
        } else row[key] = input.value.trim();
      });
      out.push(row);
    });
    return out;
  }

  /* ---------- job <-> form ---------- */

  function showJob(j) {
    job = j;
    fillTable("bar-stock", j.bars.stock);
    fillTable("bar-parts", j.bars.parts);
    fillTable("sheet-stock", j.sheets.stock);
    fillTable("sheet-parts", j.sheets.parts);
    byId("bar-kerf").value = j.bars.settings.kerf;
    byId("bar-trim").value = j.bars.settings.trim;
    byId("bar-rem").value = j.bars.settings.minRemnant;
    byId("sheet-gap").value = j.sheets.settings.gap;
    byId("sheet-margin").value = j.sheets.settings.margin;
    byId("sheet-rem").value = j.sheets.settings.minRemnant;
    byId("currency").value = j.currency;
  }

  function readJob() {
    return {
      currency: byId("currency").value,
      bars: {
        stock: readTable("bar-stock", "Bar stock"),
        parts: readTable("bar-parts", "Bar part"),
        settings: {
          kerf: intOf(byId("bar-kerf"), "Kerf"),
          trim: intOf(byId("bar-trim"), "End trim"),
          minRemnant: intOf(byId("bar-rem"), "Shortest offcut to keep")
        }
      },
      sheets: {
        stock: readTable("sheet-stock", "Sheet stock"),
        parts: readTable("sheet-parts", "Sheet part"),
        settings: {
          gap: intOf(byId("sheet-gap"), "Gap"),
          margin: intOf(byId("sheet-margin"), "Edge margin"),
          minRemnant: intOf(byId("sheet-rem"), "Shortest offcut side to keep")
        }
      }
    };
  }

  function save() {
    var j;
    try { j = readJob(); } catch (e) { return Promise.reject(e); }
    return api("PUT", "/api/job", j).then(function (saved) { job = saved; return saved; });
  }

  /* ---------- results ---------- */

  function count(parent, value, label, main) {
    var c = el("div", "c" + (main ? " main" : ""));
    c.appendChild(el("div", "n", value));
    c.appendChild(el("div", "l", label));
    parent.appendChild(c);
  }

  function partCostTable(costs) {
    var t = el("table", "breakdown");
    var head = el("tr");
    ["Part", "Cut", "Material each", "Total"].forEach(function (h, i) { head.appendChild(el("th", i ? "num" : "", h)); });
    t.appendChild(head);
    var total = 0;
    costs.forEach(function (c) {
      var tr = el("tr");
      tr.appendChild(el("td", "", c.part));
      tr.appendChild(el("td", "num", c.placed));
      tr.appendChild(el("td", "num", money(c.each)));
      tr.appendChild(el("td", "num", money(c.total)));
      total += c.total;
      t.appendChild(tr);
    });
    var tr = el("tr", "total");
    tr.appendChild(el("td", "", "Net material"));
    tr.appendChild(el("td"));
    tr.appendChild(el("td"));
    tr.appendChild(el("td", "num", money(total)));
    t.appendChild(tr);
    return t;
  }

  function unplacedBox(list) {
    if (!list.length) return null;
    var box = el("div", "warn");
    box.appendChild(el("strong", "", "Not cut: "));
    box.appendChild(document.createTextNode(list.map(function (u) { return u.qty + " × " + u.part + " — " + u.reason; }).join("; ")));
    return box;
  }

  function stockLine(stock) {
    return stock.filter(function (s) { return s.used > 0; }).map(function (s) {
      return s.used + " × " + s.stock + (s.available ? " (of " + s.available + " in the rack)" : "");
    }).join(" · ");
  }

  function actions(kind) {
    var row = el("div", "btnrow");
    var a = el("a", "btn ghost", "Download cut list (CSV)");
    a.href = "/api/" + kind + "/cutlist.csv";
    row.appendChild(a);
    var p = el("button", "btn ghost", "Print");
    p.type = "button";
    p.addEventListener("click", function () { window.print(); });
    row.appendChild(p);
    return row;
  }

  function colourOf(names) {
    var map = {};
    names.forEach(function (n, i) { map[n] = "pc pc" + (i % 8); });
    return map;
  }

  function drawBars(plan) {
    var box = byId("bar-result");
    clear(box);
    box.appendChild(el("h2", "", "Cutting plan"));
    var s = plan.summary;
    var warn = unplacedBox(plan.unplaced);
    if (warn) box.appendChild(warn);
    if (!s.bars) { box.appendChild(el("p", "empty", "Nothing could be cut.")); return; }

    var counts = el("div", "counts");
    count(counts, money(s.netCost), "net material cost" + (s.remnantCredit ? " (after " + money(s.remnantCredit) + " remnant credit)" : ""), true);
    count(counts, s.bars + (s.lowerBoundBars ? " / " + s.lowerBoundBars : ""), s.lowerBoundBars ? "bars used / fewest possible" : "bars used");
    count(counts, pct(s.yieldBp), "yield into parts");
    count(counts, pct(s.wasteBp), "scrap, kerf and trim");
    count(counts, mm(s.remnantLength), "offcuts kept");
    box.appendChild(counts);
    box.appendChild(el("p", "hint", "Draw from the rack: " + stockLine(plan.stock)));

    var legend = el("div", "legend");
    [["trim", "end trim"], ["scrap", "scrap offcut"], ["remnant", "offcut kept"]].forEach(function (l) {
      var span = el("span"); span.appendChild(el("i", l[0])); span.appendChild(document.createTextNode(l[1])); legend.appendChild(span);
    });
    box.appendChild(legend);

    var colours = colourOf(job.bars.parts.map(function (p) { return p.name; }));
    var kerf = job.bars.settings.kerf;
    plan.patterns.forEach(function (p, i) {
      var div = el("div", "pattern");
      var h = el("h3");
      h.appendChild(el("span", "x", p.count + " ×"));
      h.appendChild(el("span", "", p.stock));
      div.appendChild(h);
      var g = svg("svg", { "class": "bar", viewBox: "0 0 " + p.stockLength + " 10", preserveAspectRatio: "none", role: "img",
        "aria-label": "Pattern " + (i + 1) + ": " + p.cuts.map(function (c) { return c.part; }).join(", ") });
      g.appendChild(svg("rect", { "class": "stockbg", x: 0, y: 0, width: p.stockLength, height: 10 }));
      if (p.trim) g.appendChild(svg("rect", { "class": "trim", x: 0, y: 0, width: p.trim, height: 10 }));
      var end = p.trim;
      p.cuts.forEach(function (c) {
        var r = svg("rect", { "class": colours[c.part] || "pc pc0", x: c.offset, y: 0, width: c.length, height: 10 });
        var t = svg("title"); t.textContent = c.part + " " + c.length + " mm"; r.appendChild(t);
        g.appendChild(r);
        end = c.offset + c.length;
      });
      if (p.offcut > 0) {
        g.appendChild(svg("rect", { "class": p.remnant ? "remnant" : "scrap", x: p.stockLength - p.offcut, y: 0, width: p.offcut, height: 10 }));
      }
      div.appendChild(g);
      div.appendChild(el("p", "cuts", p.cuts.map(function (c) { return c.part + " " + c.length; }).join("  ·  ")));
      var meta = "parts " + mm(p.partsLength) + " · kerf " + mm(p.kerfLoss) + (kerf ? " (" + kerf + " mm a cut)" : "") +
        " · offcut " + mm(p.offcut) + (p.offcut ? (p.remnant ? " kept, credit " + money(p.remnantCredit) : " scrap") : "") +
        " · yield " + pct(p.yieldBp) + " · " + money(p.costEach) + " a bar";
      div.appendChild(el("p", "meta", meta));
      box.appendChild(div);
    });

    box.appendChild(el("h3", "sub", "Material cost per part"));
    box.appendChild(el("p", "hint", "Each bar's price, less any offcut kept, is shared over the parts cut from it by length, so scrap and kerf are paid for by the parts that made them."));
    box.appendChild(partCostTable(plan.partCosts));
    box.appendChild(el("p", "hint", "Method: " + plan.method + "."));
    box.appendChild(actions("bars"));
  }

  function drawSheets(plan) {
    var box = byId("sheet-result");
    clear(box);
    box.appendChild(el("h2", "", "Nesting plan"));
    var s = plan.summary;
    var warn = unplacedBox(plan.unplaced);
    if (warn) box.appendChild(warn);
    if (!s.sheets) { box.appendChild(el("p", "empty", "Nothing could be nested.")); return; }

    var counts = el("div", "counts");
    count(counts, money(s.netCost), "net material cost" + (s.remnantCredit ? " (after " + money(s.remnantCredit) + " remnant credit)" : ""), true);
    count(counts, s.sheets, "sheets used");
    count(counts, pct(s.yieldBp), "yield into parts");
    count(counts, pct(s.wasteBp), "scrap");
    count(counts, (s.remnantArea / 1e6).toFixed(3) + " m²", "offcuts kept");
    box.appendChild(counts);
    box.appendChild(el("p", "hint", "Draw from stock: " + stockLine(plan.stock)));

    var colours = colourOf(job.sheets.parts.map(function (p) { return p.name; }));
    var margin = job.sheets.settings.margin;
    plan.layouts.forEach(function (lay, i) {
      var div = el("div", "pattern");
      var h = el("h3");
      h.appendChild(el("span", "x", lay.count + " ×"));
      h.appendChild(el("span", "", lay.stock + " (" + lay.width + " × " + lay.height + ")"));
      div.appendChild(h);
      var W = lay.width, H = lay.height;
      var g = svg("svg", { "class": "sheet", viewBox: "0 0 " + W + " " + H, role: "img", "aria-label": "Layout " + (i + 1) + ", " + lay.placements.length + " parts" });
      if (margin) g.appendChild(svg("rect", { "class": "margin", x: margin, y: margin, width: W - 2 * margin, height: H - 2 * margin }));
      if (lay.remnant) {
        var r0 = lay.remnant;
        var rr = svg("rect", { "class": "remnant", x: r0.x, y: H - r0.y - r0.h, width: r0.w, height: r0.h });
        var rt = svg("title"); rt.textContent = "Offcut kept " + r0.w + " × " + r0.h + " mm"; rr.appendChild(rt);
        g.appendChild(rr);
      }
      lay.placements.forEach(function (p) {
        // Sheet coordinates run from the bottom-left corner; SVG from the top-left.
        var y = H - p.y - p.h;
        var r = svg("rect", { "class": colours[p.part] || "pc pc0", x: p.x, y: y, width: p.w, height: p.h });
        var t = svg("title"); t.textContent = p.part + " " + p.w + " × " + p.h + (p.rotated ? " (turned)" : "") + " at " + p.x + ", " + p.y; r.appendChild(t);
        g.appendChild(r);
        var size = Math.min(p.h * 0.35, p.w / Math.max(p.part.length, 4) * 1.6);
        if (size >= Math.max(W, H) / 90) {
          var label = svg("text", { x: p.x + p.w / 2, y: y + p.h / 2, "font-size": size.toFixed(0) });
          label.textContent = p.part;
          g.appendChild(label);
        }
      });
      div.appendChild(g);
      var meta = lay.placements.length + " parts · yield " + pct(lay.yieldBp) + " · " + money(lay.costEach) + " a sheet" +
        (lay.remnant ? " · offcut kept " + lay.remnant.w + " × " + lay.remnant.h + " mm, credit " + money(lay.remnantCredit) : "");
      div.appendChild(el("p", "meta", meta));
      box.appendChild(div);
    });

    box.appendChild(el("h3", "sub", "Material cost per part"));
    box.appendChild(el("p", "hint", "Each sheet's price, less the offcut kept, is shared over the parts nested on it by area."));
    box.appendChild(partCostTable(plan.partCosts));
    box.appendChild(actions("sheets"));
  }

  /* ---------- actions ---------- */

  function solve(kind) {
    flash("");
    save().then(function () {
      return api("GET", "/api/" + kind + "/plan");
    }).then(function (plan) {
      if (kind === "bars") drawBars(plan); else drawSheets(plan);
      flash("Saved and laid out.", "ok");
    }).catch(function (e) { flash(e.message, "bad"); });
  }

  function importCSV(kind, mode) {
    var text = byId(kind === "bars" ? "bar-paste" : "sheet-paste").value;
    // Keep the stock and settings typed so far: save them first, then import.
    save().then(function () {
      return api("POST", "/api/" + kind + "/parts.csv?mode=" + mode, text, true);
    }).then(function (res) {
      showJob(res.job);
      var msg = res.rows + " part" + (res.rows === 1 ? "" : "s") + " read.";
      if (res.warnings.length) msg += " Skipped: " + res.warnings.join("; ");
      flash(msg, res.warnings.length ? "bad" : "ok");
    }).catch(function (e) { flash(e.message, "bad"); });
  }

  function showTab(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) { b.setAttribute("aria-pressed", String(b.dataset.tab === name)); });
    document.querySelectorAll("[data-panel]").forEach(function (p) { p.hidden = p.dataset.panel !== name; });
  }

  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { showTab(b.dataset.tab); });
  });
  document.querySelectorAll("[data-add]").forEach(function (b) {
    b.addEventListener("click", function () { addRow(b.dataset.add, blanks[b.dataset.add]); });
  });
  document.querySelectorAll("[data-import]").forEach(function (b) {
    b.addEventListener("click", function () { importCSV(b.dataset.import, b.dataset.mode); });
  });
  byId("bar-solve").addEventListener("click", function () { solve("bars"); });
  byId("sheet-solve").addEventListener("click", function () { solve("sheets"); });
  byId("currency").addEventListener("change", function () {
    save().then(function () { flash("Currency saved.", "ok"); }).catch(function (e) { flash(e.message, "bad"); });
  });
  byId("load-example").addEventListener("click", function () {
    if (!window.confirm("Replace both stock lists and both part lists with the worked example?")) return;
    api("POST", "/api/example").then(function (j) {
      showJob(j);
      showTab("bars");
      solve("bars");
    }).catch(function (e) { flash(e.message, "bad"); });
  });

  api("GET", "/api/state").then(function (state) {
    byId("data-file").textContent = state.dataFile.split(/[\\/]/).pop();
    byId("data-path").textContent = state.dataFile;
    showJob(state.job);
  }).catch(function (e) { flash("Could not load the job: " + e.message, "bad"); });
})();
