// 道具浮動說明：用 fixed 定位，避免被表格的捲動容器裁掉。
(() => {
  let open = null;
  const hide = () => { if (open) { open.classList.remove("show"); open = null; } };
  const show = (item) => {
    const tip = item.querySelector(".tip");
    if (!tip || tip === open) return;
    hide();
    tip.classList.add("show");
    open = tip;
    const a = item.getBoundingClientRect(), t = tip.getBoundingClientRect(), gap = 8;
    let x = a.left, y = a.bottom + gap;
    if (y + t.height > innerHeight - gap) y = a.top - t.height - gap;
    y = Math.max(gap, y);
    x = Math.max(gap, Math.min(x, document.documentElement.clientWidth - t.width - gap));
    tip.style.left = x + "px";
    tip.style.top = y + "px";
  };
  for (const item of document.querySelectorAll(".item")) {
    item.addEventListener("mouseenter", () => show(item));
    item.addEventListener("mouseleave", hide);
    item.addEventListener("focus", () => show(item));
    item.addEventListener("blur", hide);
  }
  addEventListener("scroll", hide, true);
  addEventListener("keydown", (e) => { if (e.key === "Escape") hide(); });
})();
