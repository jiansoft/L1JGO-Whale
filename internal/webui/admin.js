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
      });
    }
    // 送出失敗後帶著錯誤訊息回來時直接打開
    if (dialog.hasAttribute("data-open")) dialog.showModal();
  }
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
