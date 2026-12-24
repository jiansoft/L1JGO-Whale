// 管理功能的互動：跳出視窗，以及新增道具的查詢提示。
(() => {
  for (const button of document.querySelectorAll("[data-dialog]")) {
    button.addEventListener("click", () => document.getElementById(button.dataset.dialog).showModal());
  }
  for (const dialog of document.querySelectorAll("dialog.modal")) {
    for (const button of dialog.querySelectorAll("[data-close]")) {
      button.addEventListener("click", () => dialog.close());
    }
    // 關閉即放棄：能力值還原成原本的值，密碼一律清掉
    dialog.addEventListener("close", () => {
      const active = new Set([...dialog.querySelectorAll("[name=old_buff]")].map((i) => i.value));
      for (const box of dialog.querySelectorAll("[name=buff]")) box.checked = active.has(box.value);
      for (const old of dialog.querySelectorAll("[name^=old_]:not([name=old_buff])")) {
        old.form.elements[old.name.slice(4)].value = old.value;
      }
      for (const password of dialog.querySelectorAll("[type=password]")) password.value = "";
    });
    for (const button of dialog.querySelectorAll("[data-uncheck]")) {
      button.addEventListener("click", () => {
        for (const box of dialog.querySelectorAll("[name=buff]:enabled")) box.checked = false;
        dialog.dispatchEvent(new Event("buffs-updated"));
      });
    }
    // 送出失敗後帶著錯誤訊息回來時直接打開
    if (dialog.hasAttribute("data-open")) dialog.showModal();
  }
})();

// 封鎖 IP：解除視窗顯示所選的那一筆。
(() => {
  const dialog = document.getElementById("unban-dlg");
  if (!dialog) return;
  for (const button of document.querySelectorAll("[data-unban]")) {
    button.addEventListener("click", () => {
      dialog.querySelector("[name=ip]").value = button.dataset.unban;
      dialog.querySelector("[data-unban-show]").textContent = button.dataset.unban;
      dialog.showModal();
    });
  }
})();

// 道具流向：補回視窗顯示所選的那一筆。
(() => {
  const dialog = document.getElementById("restore-dlg");
  if (!dialog) return;
  for (const button of document.querySelectorAll("[data-restore]")) {
    button.addEventListener("click", () => {
      dialog.querySelector("[name=flow]").value = button.dataset.restore;
      dialog.querySelector("[data-restore-show=item]").textContent = button.dataset.restoreItem;
      dialog.querySelector("[data-restore-show=count]").textContent = button.dataset.restoreCount;
      dialog.querySelector("[data-restore-show=reason]").textContent = button.dataset.restoreReason;
      dialog.showModal();
    });
  }
})();

// Buff 編輯視窗：即時檢查勾選衝突與取代提示，並在衝突卡片上標示紅框。
(() => {
  const dialog = document.getElementById("buff-dlg");
  if (!dialog) return;
  const form = dialog.querySelector("form");
  const conflictBox = dialog.querySelector("[data-buff-conflicts]");
  const conflictList = conflictBox?.querySelector("ul");
  const replaceBox = dialog.querySelector("[data-buff-replaces]");
  const active = new Set([...dialog.querySelectorAll("[name=old_buff]")].map((i) => i.value));
  const opts = [...dialog.querySelectorAll(".buff-opt[data-buff-id]")].map((el) => ({
    el,
    box: el.querySelector("[name=buff]"),
    id: el.dataset.buffId,
    name: el.dataset.buffName || el.dataset.buffId,
    ex: new Set((el.dataset.ex || "").split(",").filter(Boolean)),
    speed: el.dataset.speed || "",
    group: el.dataset.group || "同類互斥效果",
  }));

  const evaluate = () => {
    const added = opts.filter((o) => o.box?.checked && !active.has(o.id));
    const kept = opts.filter((o) => o.box?.checked && active.has(o.id));
    const inAdd = new Set(added.map((o) => o.id));
    const move = added.filter((o) => o.speed === "move");
    const brave = added.filter((o) => o.speed === "brave");
    const inMove = new Set(move.map((o) => o.id));
    const inBrave = new Set(brave.map((o) => o.id));

    const groups = [];
    if (move.length > 1) groups.push({ reason: "移動加速", items: move });
    if (brave.length > 1) groups.push({ reason: "攻擊加速", items: brave });

    const adj = new Map();
    const link = (a, b) => {
      if (!adj.has(a)) adj.set(a, new Set());
      adj.get(a).add(b);
    };
    for (const o of added) {
      for (const ex of o.ex) {
        if (!inAdd.has(ex) || ex === o.id) continue;
        if (move.length > 1 && inMove.has(o.id) && inMove.has(ex)) continue;
        if (brave.length > 1 && inBrave.has(o.id) && inBrave.has(ex)) continue;
        link(o.id, ex);
        link(ex, o.id);
      }
    }
    const visited = new Set();
    for (const o of added) {
      if (visited.has(o.id) || !adj.has(o.id)) continue;
      const compSet = new Set([o.id]);
      const queue = [o.id];
      visited.add(o.id);
      while (queue.length) {
        const cur = queue.shift();
        for (const nb of adj.get(cur) || []) {
          if (!visited.has(nb)) {
            visited.add(nb);
            compSet.add(nb);
            queue.push(nb);
          }
        }
      }
      const items = added.filter((x) => compSet.has(x.id));
      if (items.length > 1) {
        const firstGroup = items[0].group;
        const reason = items.every((x) => x.group === firstGroup) ? firstGroup : "同類互斥效果";
        groups.push({ reason, items });
      }
    }

    const conflictIDs = new Set();
    for (const g of groups) {
      for (const item of g.items) conflictIDs.add(item.id);
    }
    for (const o of opts) o.el.classList.toggle("conflict", conflictIDs.has(o.id));

    if (conflictBox && conflictList) {
      conflictList.replaceChildren(
        ...groups.map((g) => {
          const li = document.createElement("li");
          li.textContent = `${g.reason}：${g.items.map((x) => x.name).join("、")}`;
          return li;
        }),
      );
      conflictBox.hidden = groups.length === 0;
    }

    if (replaceBox) {
      const notes = [];
      for (const a of added) {
        const replaced = kept
          .filter((k) => a.ex.has(k.id) || (a.speed && a.speed === k.speed))
          .map((k) => k.name);
        if (replaced.length) notes.push(`「${a.name}」將取代目前生效的「${replaced.join("、")}」`);
      }
      replaceBox.replaceChildren();
      if (notes.length) {
        const title = document.createElement("b");
        title.textContent = "儲存時會自動取代目前生效的互斥 Buff：";
        const ul = document.createElement("ul");
        for (const text of notes) {
          const li = document.createElement("li");
          li.textContent = text;
          ul.append(li);
        }
        replaceBox.append(title, ul);
      }
      replaceBox.hidden = notes.length === 0;
    }
    return groups.length > 0;
  };

  form?.addEventListener("change", (e) => {
    if (e.target?.name === "buff") evaluate();
  });
  form?.addEventListener("submit", (e) => {
    if (evaluate()) {
      e.preventDefault();
      conflictBox?.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  });
  dialog.addEventListener("close", evaluate);
  dialog.addEventListener("buffs-updated", evaluate);
  evaluate();
})();

// 新增倉庫道具：邊打邊查（方向鍵選取、Enter 帶入），可連續加入清單後一次放入倉庫。
(() => {
  const form = document.querySelector("form.additem");
  if (!form) return;
  const input = form.querySelector("[data-item-search]");
  const hidden = form.querySelector("[name=item_id]");
  const list = form.querySelector(".suggest");
  const picked = form.querySelector(".picked");
  const groupSel = form.querySelector("[data-item-group]");
  const enchant = form.querySelector("[name=enchant]");
  const count = form.querySelector("[name=count]");
  const bless = form.querySelector("[name=bless]");
  const errorBox = form.parentElement.querySelector("[data-add-error]");
  const stagedBox = form.querySelector("[data-staged]");
  const stagedList = form.querySelector("[data-staged-list]");
  const commitBtn = form.querySelector("[data-commit]");
  const maxBatch = Number(form.dataset.maxBatch) || 50;
  const blessNames = { "": "道具預設", 0: "祝福", 1: "一般", 2: "詛咒" };
  let hits = [], active = -1, timer = 0, request = null, current = null;
  const staged = [];

  const close = () => {
    list.hidden = true;
    input.setAttribute("aria-expanded", "false");
    active = -1;
  };

  const el = (tag, cls, text) => {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined) n.textContent = text;
    return n;
  };

  const highlight = (i) => {
    active = i;
    [...list.children].forEach((li, n) => li.classList.toggle("on", n === i));
    if (i >= 0) {
      list.children[i].scrollIntoView({ block: "nearest" });
      input.setAttribute("aria-activedescendant", list.children[i].id);
    }
  };

  const pick = (hit) => {
    current = hit;
    hidden.value = hit.id;
    input.value = hit.name;
    enchant.disabled = !hit.enchant || hit.stackable;
    if (enchant.disabled) enchant.value = "0";
    count.max = hit.stackable ? "2000000000" : "100";
    picked.textContent = `已選：#${hit.id} ${hit.name}${hit.bless ? "（" + hit.bless + "）" : ""}（${hit.kind}${hit.stackable ? "，可堆疊" : ""}）`;
    close();
  };

  const render = () => {
    list.replaceChildren();
    if (!hits.length) {
      list.append(el("li", "none", "找不到符合的道具"));
    }
    hits.forEach((hit, i) => {
      const li = el("li");
      li.id = `sg-${i}`;
      li.setAttribute("role", "option");
      const icon = el("span", hit.icon ? "icon" : "icon no-img");
      if (hit.icon) {
        const img = el("img");
        img.src = `/icons/${hit.icon}.png`;
        img.alt = "";
        icon.append(img);
      }
      const name = el("span", "sg-name", hit.name);
      const meta = el("small", "", `${hit.kind} #${hit.id}${hit.icon ? "" : "・客戶端無圖示"}`);
      if (hit.bless) name.append(el("em", "bless-tag " + (hit.bless === "祝福" ? "bl" : "cu"), hit.bless));
      li.append(icon, name, meta);
      // mousedown 先於輸入框的 blur
      li.addEventListener("mousedown", (e) => { e.preventDefault(); pick(hit); });
      list.append(li);
    });
    list.hidden = false;
    input.setAttribute("aria-expanded", "true");
    highlight(hits.length ? 0 : -1);
  };

  const search = async () => {
    const q = input.value.trim();
    const group = groupSel?.value ?? "";
    if (request) request.abort();
    if (!q && !group) { close(); return; }
    request = new AbortController();
    try {
      const res = await fetch(`/api/items?q=${encodeURIComponent(q)}&group=${encodeURIComponent(group)}`, { signal: request.signal });
      if (!res.ok) return;
      hits = await res.json();
      render();
    } catch (e) {
      if (e.name !== "AbortError") picked.textContent = "查詢失敗，請重試";
    }
  };

  // 換分類：直接列出該分類的道具（有輸入關鍵字就在分類內搜尋）
  groupSel?.addEventListener("change", () => {
    clearTimeout(timer);
    search();
    input.focus();
  });
  input.addEventListener("input", () => {
    current = null;
    hidden.value = "";
    picked.textContent = "";
    clearTimeout(timer);
    timer = setTimeout(search, 150);
  });
  input.addEventListener("keydown", (e) => {
    if (list.hidden) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const step = e.key === "ArrowDown" ? 1 : -1;
      if (hits.length) highlight((active + step + hits.length) % hits.length);
    } else if (e.key === "Enter" && !e.isComposing) {
      // 中文輸入法組字中的 Enter 不可以拿來選道具
      e.preventDefault();
      if (active >= 0) pick(hits[active]);
    } else if (e.key === "Escape") {
      e.preventDefault(); // 先收清單，不要連視窗一起關掉
      close();
    }
  });
  input.addEventListener("blur", close);
  // 拖曳清單捲軸時不讓輸入框失焦
  list.addEventListener("mousedown", (e) => e.preventDefault());

  // ---- 待放入清單 ----
  const flag = (text) => {
    if (!errorBox) return;
    errorBox.textContent = text;
    errorBox.hidden = !text;
  };

  const renderStaged = () => {
    stagedList.replaceChildren();
    staged.forEach((s, i) => {
      const li = el("li");
      const icon = el("span", s.hit.icon ? "icon" : "icon no-img");
      if (s.hit.icon) {
        const img = el("img");
        img.src = `/icons/${s.hit.icon}.png`;
        img.alt = "";
        icon.append(img);
      }
      const title = (s.enchant ? `+${s.enchant} ` : "") + s.hit.name + (s.hit.bless ? `（${s.hit.bless}）` : "") + ` #${s.hit.id}`;
      const name = el("span", "st-name", title);
      name.title = title;
      const meta = el("small", "", `${blessNames[s.bless]} ×${s.count.toLocaleString()}`);
      const remove = el("button", "btn-ghost", "移除");
      remove.type = "button";
      remove.addEventListener("click", () => {
        staged.splice(i, 1);
        renderStaged();
      });
      li.append(icon, name, meta, remove);
      stagedList.append(li);
    });
    stagedBox.hidden = staged.length === 0;
    form.querySelector("[data-staged-count]").textContent = staged.length;
    form.querySelector("[data-commit-count]").textContent = staged.length;
  };

  // 目前填的道具加進清單；失敗時顯示原因並回傳 false
  const stage = () => {
    flag("");
    if (!current || !hidden.value) return flag("請從清單中選一個道具。"), false;
    const n = Number(count.value);
    const top = current.stackable ? 2_000_000_000 : 100;
    if (!Number.isInteger(n) || n < 1 || n > top) {
      return flag(current.stackable ? "數量要在 1 到 20 億之間。" : "不可堆疊的道具一次最多 100 個。"), false;
    }
    const ench = enchant.disabled ? 0 : Number(enchant.value || 0);
    if (!Number.isInteger(ench) || ench < 0 || ench > 20) return flag("強化值要在 0 到 20 之間。"), false;

    const same = staged.find((s) => s.hit.id === current.id && s.enchant === ench && s.bless === bless.value);
    if (same && current.stackable) {
      if (same.count + n > 2_000_000_000) return flag("同一個道具加起來會超過 20 億。"), false;
      same.count += n;
    } else if (staged.length >= maxBatch) {
      return flag(`一次最多放入 ${maxBatch} 項，請先送出再繼續。`), false;
    } else {
      staged.push({ hit: current, count: n, enchant: ench, bless: bless.value });
    }
    current = null;
    hidden.value = "";
    input.value = "";
    picked.textContent = "";
    count.value = "1";
    enchant.disabled = false;
    enchant.value = "0";
    bless.value = "";
    renderStaged();
    input.focus();
    return true;
  };

  const commit = async () => {
    // 已選好道具但沒按「加入清單」就直接送出：視為最後一筆
    if (hidden.value && !stage()) return;
    if (!staged.length) return flag("請先加入至少一個道具。");
    flag("");
    const body = new URLSearchParams();
    for (const s of staged) {
      body.append("item_id", s.hit.id);
      body.append("count", s.count);
      body.append("enchant", s.enchant);
      body.append("bless", s.bless);
    }
    body.set("wh", form.elements.wh.value);
    body.set("password", form.elements.password.value);
    commitBtn.disabled = true;
    try {
      const res = await fetch(form.action, {
        method: "POST",
        headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" },
        body,
      });
      if (!res.ok) return flag(`送出失敗（HTTP ${res.status}）。`);
      const data = await res.json();
      if (!data.ok) return flag(data.message || "寫入失敗。");
      const target = new URL(data.redirect, location.href);
      const samePage = target.pathname + target.search === location.pathname + location.search;
      location.href = target.href;
      if (samePage) location.reload(); // 只差 #fragment 時瀏覽器不會重新載入
    } catch {
      flag("連線失敗，請重試。");
    } finally {
      commitBtn.disabled = false;
    }
  };

  form.addEventListener("submit", (e) => {
    e.preventDefault();
    if (e.submitter?.hasAttribute("data-stage")) stage();
    else commit();
  });
  // 密碼欄按 Enter 是要送出，不是加入清單
  form.elements.password.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.isComposing) {
      e.preventDefault();
      commitBtn.click();
    }
  });
  form.querySelector("[data-staged-clear]").addEventListener("click", () => {
    staged.length = 0;
    renderStaged();
  });
  renderStaged();
})();

// 勾選刪除（倉庫 wh、背包 bag 共用）：勾選、全選，開啟確認視窗時列出要刪的內容。
for (const scope of ["wh", "bag"]) {
  const open = document.querySelector(`[data-del-open="${scope}"]`);
  const dialog = open && document.getElementById(open.dataset.dialog);
  if (!open || !dialog) continue;
  const root = document.getElementById(scope === "bag" ? "bag" : "warehouse");
  const rows = [...document.querySelectorAll(`[data-del-row="${scope}"]`)];
  const all = document.querySelector(`[data-del-all="${scope}"]`);
  const counters = document.querySelectorAll(`[data-del-count="${scope}"]`);
  const list = dialog.querySelector(`[data-del-list="${scope}"]`);

  const chips = [...root.querySelectorAll("[data-group-chips] .chip")];
  const cellOf = (r) => r.closest(".cell");
  const visible = () => rows.filter((r) => !cellOf(r).hidden);
  const checked = () => rows.filter((r) => r.checked);
  const sync = () => {
    const n = checked().length;
    const shown = visible().length;
    for (const c of counters) c.textContent = n;
    open.disabled = n === 0;
    all.checked = n > 0 && n === shown;
    all.indeterminate = n > 0 && n < shown;
    all.disabled = shown === 0;
    for (const r of rows) r.closest(".cell")?.classList.toggle("picked-row", r.checked);
  };

  for (const r of rows) r.addEventListener("change", sync);
  all.addEventListener("change", () => {
    for (const r of visible()) r.checked = all.checked;
    sync();
  });
  // 依分類篩選；被藏起來的列一律取消勾選，避免刪到看不見的東西
  for (const chip of chips) {
    chip.addEventListener("click", () => {
      const group = chip.dataset.group;
      for (const c of chips) c.classList.toggle("on", c === chip);
      for (const r of rows) {
        const cell = cellOf(r);
        cell.hidden = group !== "" && cell.dataset.group !== group;
        if (cell.hidden) r.checked = false;
      }
      sync();
    });
  }
  open.addEventListener("click", () => {
    list.replaceChildren(
      ...checked().map((r) => {
        const cell = r.closest(".cell");
        const li = document.createElement("li");
        const name = document.createElement("span");
        name.className = "st-name";
        name.textContent = cell.querySelector(".iname")?.textContent ?? "";
        const meta = document.createElement("small");
        meta.textContent = `${cell.querySelector(".cell-note")?.textContent ?? ""} ${cell.querySelector(".cell-side")?.textContent ?? ""}`.trim();
        li.append(name, meta);
        return li;
      }),
    );
  });
  // 重新整理或上一頁時瀏覽器可能保留勾選狀態
  addEventListener("pageshow", sync);
  sync();
}
