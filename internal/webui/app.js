(function () {
  var root = document.documentElement;
  var savedTheme = null;
  try { savedTheme = localStorage.getItem("l1jgo-theme"); } catch (e) {}
  if (savedTheme === "light" || savedTheme === "dark") {
    root.setAttribute("data-theme", savedTheme);
  }

  document.querySelectorAll("[data-theme-toggle]").forEach(function (btn) {
    var sync = function () {
      btn.textContent = root.getAttribute("data-theme") === "light" ? "☀ 淺色" : "☾ 深色";
    };
    sync();
    btn.addEventListener("click", function () {
      var next = root.getAttribute("data-theme") === "light" ? "dark" : "light";
      root.setAttribute("data-theme", next);
      try { localStorage.setItem("l1jgo-theme", next); } catch (e) {}
      sync();
    });
  });

  var savedDensity = null;
  try { savedDensity = localStorage.getItem("l1jgo-density"); } catch (e) {}
  if (savedDensity === "compact" || savedDensity === "normal") {
    root.setAttribute("data-density", savedDensity);
  }
  document.querySelectorAll("[data-density-btn]").forEach(function (btn) {
    if (btn.getAttribute("data-density-btn") === (savedDensity || "normal")) {
      document.querySelectorAll("[data-density-btn]").forEach(function (b) { b.classList.remove("on"); });
      btn.classList.add("on");
    }
    btn.addEventListener("click", function () {
      var mode = btn.getAttribute("data-density-btn");
      root.setAttribute("data-density", mode);
      try { localStorage.setItem("l1jgo-density", mode); } catch (e) {}
      document.querySelectorAll("[data-density-btn]").forEach(function (b) {
        b.classList.toggle("on", b === btn);
      });
    });
  });

  // Mobile sidebar drawer
  var rail = document.querySelector(".rail");
  var menu = document.querySelector("[data-menu]");
  if (menu && rail) {
    menu.addEventListener("click", function (e) {
      e.stopPropagation();
      rail.classList.toggle("open");
    });
    document.addEventListener("click", function (e) {
      if (rail.classList.contains("open") && !rail.contains(e.target)) {
        rail.classList.remove("open");
      }
    });
  }

  // Command palette (Ctrl+K)
  var modal = document.getElementById("cmd-modal");
  var input = document.getElementById("cmd-input");
  var items = document.querySelectorAll("#cmd-list li");
  var openCmd = function () {
    if (!modal) return;
    modal.classList.add("open");
    setTimeout(function () { if (input) input.focus(); }, 20);
  };
  var closeCmd = function () {
    if (modal) modal.classList.remove("open");
  };
  document.querySelectorAll("[data-cmd-open]").forEach(function (b) {
    b.addEventListener("click", openCmd);
  });
  if (modal) {
    modal.addEventListener("click", function (e) {
      if (e.target === modal) closeCmd();
    });
    document.addEventListener("keydown", function (e) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        openCmd();
      } else if (e.key === "Escape") {
        closeCmd();
      }
    });
  }
  if (input) {
    input.addEventListener("input", function () {
      var q = input.value.trim().toLowerCase();
      items.forEach(function (li) {
        li.style.display = li.textContent.toLowerCase().indexOf(q) >= 0 ? "" : "none";
      });
    });
  }

  // Character inspector workspace tabs (progressive enhancement)
  document.querySelectorAll("[data-ws-tabs]").forEach(function (wrap) {
    wrap.classList.add("js-tabs");
    var btns = wrap.querySelectorAll(".ws-tab");
    var panels = wrap.querySelectorAll(".tab-panel");
    var activate = function (id) {
      var found = false;
      panels.forEach(function (p) {
        var on = p.id === id;
        if (on) found = true;
        p.classList.toggle("on", on);
      });
      if (!found && panels.length > 0) {
        id = panels[0].id;
        panels[0].classList.add("on");
      }
      btns.forEach(function (b) {
        b.classList.toggle("on", b.getAttribute("data-tab") === id);
      });
    };
    btns.forEach(function (btn) {
      btn.addEventListener("click", function () {
        var id = btn.getAttribute("data-tab");
        activate(id);
        if (history.replaceState) {
          history.replaceState(null, "", "#" + id);
        }
      });
    });
    var hash = location.hash ? location.hash.slice(1) : "";
    activate(hash || (panels[0] ? panels[0].id : ""));
  });
})();
