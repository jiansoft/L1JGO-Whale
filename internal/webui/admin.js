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

// 新增倉庫道具的查詢提示：邊打邊查，方向鍵選取、Enter 帶入。
(() => {
  const form = document.querySelector("form.additem");
  if (!form) return;
  const input = form.querySelector("[data-item-search]");
  const hidden = form.querySelector("[name=item_id]");
  const list = form.querySelector(".suggest");
  const picked = form.querySelector(".picked");
  const enchant = form.querySelector("[name=enchant]");
  const count = form.querySelector("[name=count]");
  let hits = [], active = -1, timer = 0, request = null;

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
    hidden.value = hit.id;
    input.value = hit.name;
    input.setCustomValidity("");
    enchant.disabled = !hit.enchant || hit.stackable;
    if (enchant.disabled) enchant.value = "0";
    count.max = hit.stackable ? "2000000000" : "100";
    picked.textContent = `已選：#${hit.id} ${hit.name}（${hit.kind}${hit.stackable ? "，可堆疊" : ""}）`;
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
    if (request) request.abort();
    if (!q) { close(); return; }
    request = new AbortController();
    try {
      const res = await fetch(`/api/items?q=${encodeURIComponent(q)}`, { signal: request.signal });
      if (!res.ok) return;
      hits = await res.json();
      render();
    } catch (e) {
      if (e.name !== "AbortError") picked.textContent = "查詢失敗，請重試";
    }
  };

  input.addEventListener("input", () => {
    hidden.value = "";
    picked.textContent = "";
    input.setCustomValidity("請從清單中選一個道具");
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
  if (!hidden.value) input.setCustomValidity("請從清單中選一個道具");
})();
