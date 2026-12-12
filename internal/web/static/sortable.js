// Drag to reorder.
//
// Two users of it on the shop screen: the lists of lessons and packages,
// which submit their new order to the server, and the bullet lines inside
// a package form, which are just fields whose order is their order when
// the form is posted. Both work the same way, so there is one piece of
// code rather than two that drift.
//
// Plain HTML5 drag events, no library: the lists are short, the rows are
// already in the DOM, and the whole behaviour is forty lines. Delegated
// from the document so it survives an htmx swap without rebinding.
(function () {
  "use strict";

  var dragging = null;

  function container(el) {
    return el && el.closest("[data-sortable], [data-lines]");
  }

  // after decides which side of a row the pointer is on, so the gap opens
  // where the row will actually land rather than always below.
  function rowBelow(box, y) {
    var rows = Array.prototype.slice.call(box.querySelectorAll("[data-row]"));
    for (var i = 0; i < rows.length; i++) {
      if (rows[i] === dragging) continue;
      var r = rows[i].getBoundingClientRect();
      if (y < r.top + r.height / 2) return rows[i];
    }
    return null;
  }

  document.addEventListener("dragstart", function (e) {
    var row = e.target.closest && e.target.closest("[data-row]");
    if (!row || !container(row)) return;
    dragging = row;
    row.classList.add("is-dragging");
    container(row).classList.add("is-sorting");
    // Required by Firefox, which will not start a drag without data.
    try {
      e.dataTransfer.effectAllowed = "move";
      e.dataTransfer.setData("text/plain", "");
    } catch (err) {}
  });

  document.addEventListener("dragover", function (e) {
    if (!dragging) return;
    var box = container(e.target);
    if (!box || box !== container(dragging)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";

    var next = rowBelow(box, e.clientY);
    if (next) box.insertBefore(dragging, next);
    else box.appendChild(dragging);
  });

  document.addEventListener("dragend", function () {
    if (!dragging) return;
    var box = container(dragging);
    dragging.classList.remove("is-dragging");
    dragging = null;
    if (!box) return;
    box.classList.remove("is-sorting");

    // Bullet lines need no save of their own: they are fields, and their
    // order is read when the form around them is submitted. A reorderable
    // list of catalogue rows has to tell the server itself — it cannot be
    // a form, because every row contains one.
    var intent = box.getAttribute("data-order");
    if (intent) save(box, intent);
  });

  // save posts the arrangement and swaps the page in, the way htmx would
  // have. Rows that moved are already where the owner put them, so a
  // failure is the only thing worth interrupting them for.
  function save(box, intent) {
    var body = new URLSearchParams();
    body.append("intent", intent);
    Array.prototype.forEach.call(box.querySelectorAll("[data-row]"), function (r) {
      body.append("id", r.getAttribute("data-id"));
    });

    fetch("/catalogue", {
      method: "POST",
      headers: {
        "Content-Type": "application/x-www-form-urlencoded",
        "HX-Request": "true"
      },
      body: body.toString(),
      credentials: "same-origin"
    })
      .then(function (res) {
        if (!res.ok) throw new Error(res.status);
        return res.text();
      })
      .then(function (html) {
        var main = document.getElementById("main");
        if (!main) return;
        main.innerHTML = html;
        if (window.htmx) window.htmx.process(main);
      })
      .catch(function () {
        box.classList.add("sort-failed");
      });
  }

  // Adding and removing bullet lines.
  document.addEventListener("click", function (e) {
    var add = e.target.closest && e.target.closest("[data-add-line]");
    if (add) {
      var box = add.parentElement.querySelector("[data-lines]");
      var last = box.querySelector("[data-row]:last-child");
      if (!last) return;
      var copy = last.cloneNode(true);
      copy.querySelector("input").value = "";
      box.appendChild(copy);
      copy.querySelector("input").focus();
      return;
    }

    var kill = e.target.closest && e.target.closest("[data-remove-line]");
    if (!kill) return;
    var row = kill.closest("[data-row]");
    var lines = row && row.closest("[data-lines]");
    if (!lines) return;
    // Never leave none: an empty list with no field in it gives the owner
    // nothing to click, and "Add a line" would have nothing to copy.
    if (lines.querySelectorAll("[data-row]").length > 1) row.remove();
    else row.querySelector("input").value = "";
  });
})();
