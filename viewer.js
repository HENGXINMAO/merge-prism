"use strict";
(() => {
  const $ = (id) => document.getElementById(id);
  const report = JSON.parse($("data").textContent);
  const { routes, base, tips, trees, clean, comparisons } = report;
  const el = (tag, text = "", cls = "") => {
    const e = document.createElement(tag);
    e.textContent = text;
    if (cls) e.className = cls;
    return e;
  };
  const num = (i) => String(i + 1).padStart(2, "0");
  const group = (id) => String.fromCharCode(65 + trees.indexOf(id));
  const abbreviated = (id) => id.slice(0, 10);
  const badge = (r) =>
    r.tree
      ? el("span", "Tree " + group(r.tree), r.tree === trees[0] ? "badge good" : "badge alternate")
      : el("span", "Blocked", "badge bad");
  const status = {
    included: "Included earlier",
    merged: "Merged",
    conflict: "Conflict",
    skipped: "Skipped",
  };
  const noun = (n, w) => n + " " + w + (n === 1 ? "" : "s");
  let current = routes.findIndex((r) => r.tree && r.tree !== trees[0]);
  if (current < 0) current = 0;
  let mode = "all";

  // Trim only a common display prefix. Every full name remains in the inspector.
  const shared = tips[0].name.split("/").slice(0, -1);
  while (shared.length && !tips.every((t) => t.name.startsWith(shared.join("/") + "/")))
    shared.pop();
  const short = (name) => name.split("/").slice(shared.length).join("/");
  $("base").append(
    el("strong", base.name),
    el("span", abbreviated(base.commit)),
    el("span", "· " + tips.length + " branches"),
  );
  $("headline").textContent = clean + " of " + routes.length + " orders merge cleanly";
  $("verdict").textContent =
    trees.length > 1
      ? "Clean merges produced " +
        trees.length +
        " distinct file trees. Compare the results before choosing an order."
      : clean === 0
        ? "Every order stops at a conflict. Select an order to see where."
        : "All clean orders yield the same file tree. A clean merge does not verify behavior.";
  for (const ref of [base, ...tips]) {
    const line = el("p");
    line.append(el("b", ref.name), el("code", ref.commit));
    $("pins").append(line);
    if (ref !== base) $("first").append(new Option(short(ref.name), ref.name));
  }
  const counts = trees.map((tree) => [group(tree), routes.filter((r) => r.tree === tree).length]);
  if (routes.length > clean) counts.push(["×", routes.length - clean]);
  const histogram = el("div", "", "histogram");
  for (const [label, count] of counts) {
    const cells = el("div", "", "samples");
    for (let i = 0; i < count; i++)
      cells.append(el("span", label, label === "×" ? "stop" : label === "A" ? "one" : "two"));
    histogram.append(cells);
  }
  $("distribution").append(
    histogram,
    el("span", noun(trees.length, "tree") + "  ·  " + (routes.length - clean) + " blocked"),
  );
  for (const label of ["#", ...tips.map((_, i) => "Step " + (i + 1)), "Outcome"])
    $("head").append(el("span", label));
  $("head").classList.add("n" + tips.length);
  for (const delta of comparisons)
    $("tree").append(new Option("Tree " + group(delta.right), delta.right));

  function renderDiff() {
    const delta = comparisons.find((d) => d.right === $("tree").value);
    if (!delta) return;
    const out = $("changes");
    out.replaceChildren();
    out.append(el("div", abbreviated(delta.left) + " → " + abbreviated(delta.right), "hash"));
    out.append(el("p", noun(delta.count, "changed path"), "small"));
    for (const path of delta.paths) out.append(el("code", path, "file"));
    if (delta.count > delta.paths.length)
      out.append(el("p", "Showing the first 100 paths.", "small"));
    if (!delta.patch) {
      out.append(el("p", "Use -patch to include a source preview.", "note"));
      return;
    }
    const patch = el("pre");
    for (const s of delta.patch.split("\n")) {
      let cls = "context";
      if (
        s.startsWith("+++ ") ||
        s.startsWith("--- ") ||
        s.startsWith("diff ") ||
        s.startsWith("index ")
      )
        cls = "meta";
      else if (s.startsWith("+")) cls = "added";
      else if (s.startsWith("-")) cls = "removed";
      else if (s.startsWith("@@")) cls = "hunk";
      patch.append(el("span", s + "\n", cls));
    }
    out.append(patch);
    if (delta.truncated) out.append(el("p", "Preview limited to 16 KiB.", "note"));
  }
  function inspect() {
    const area = $("detail"),
      r = routes[current];
    area.replaceChildren();
    $("compare").hidden = true;
    $("download").disabled = !r;
    if (!r) {
      area.append(el("p", "Choose another filter to inspect an order."));
      return;
    }
    const title = el("div", "", "top");
    title.append(el("h2", "Order " + num(current)), badge(r));
    area.append(title);
    const chain = el("ol");
    for (const step of r.steps) {
      const li = el("li", "", step.state);
      const line = el("div", "", "step");
      line.append(el("b", step.branch), el("small", status[step.state]));
      li.append(line);
      const id = tips.find((t) => t.name === step.branch).commit;
      li.append(
        el("code", abbreviated(id) + (step.tree ? "  →  " + abbreviated(step.tree) : "")),
      );
      chain.append(li);
    }
    area.append(chain);
    if (!r.tree) {
      const stopped = r.steps.find((s) => s.state === "conflict");
      const box = el("div", "", "blocked");
      box.append(el("h3", "Stopped at " + stopped.branch));
      if (stopped.paths?.length) {
        for (const name of stopped.paths) box.append(el("code", name, "file"));
      } else box.append(el("p", "Git reported a conflict without a path list."));
      box.append(
        el(
          "p",
          "Remaining tips were not attempted. Resolve the conflict separately and simulate the updated refs.",
        ),
      );
      area.append(box);
    } else {
      const n = routes.filter((o) => o.tree === r.tree).length;
      const outcome = el("div", "", "outcome");
      outcome.append(
        el("p", "Tree " + group(r.tree) + " · " + noun(n, "order")),
        el("code", r.tree),
      );
      area.append(outcome);
      if (comparisons.length) {
        $("compare").hidden = false;
        if (r.tree !== trees[0]) $("tree").value = r.tree;
        renderDiff();
      }
    }
  }

  function draw() {
    const list = $("orders");
    list.replaceChildren();
    const ids = routes
      .map((_, i) => i)
      .filter((i) => {
        const r = routes[i];
        return (
          (!$("first").value || r.steps[0].branch === $("first").value) &&
          (mode === "all" || !!r.tree === (mode === "clean"))
        );
      });
    if (!ids.includes(current)) current = ids[0] ?? -1;
    $("showing").textContent = ids.length + " / " + routes.length;
    for (const i of ids) {
      const r = routes[i],
        button = el("button", "", "order n" + tips.length);
      button.setAttribute("aria-pressed", String(i === current));
      button.setAttribute(
        "aria-label",
        "Order " + num(i) + " " + r.steps.map((s) => s.branch + " " + status[s.state]).join(", "),
      );
      button.append(el("span", num(i), "number"));
      r.steps.forEach((step, k) => {
        const cell = el("span", "", "tip " + step.state);
        cell.title = step.branch + " · " + status[step.state];
        cell.append(el("span", short(step.branch)));
        if (k < tips.length - 1) cell.append(el("i", "→"));
        button.append(cell);
      });
      button.append(badge(r));
      button.onclick = () => {
        current = i;
        for (const peer of list.children)
          peer.setAttribute("aria-pressed", String(peer === button));
        inspect();
      };
      list.append(button);
    }
    if (!ids.length) list.append(el("p", "No order matches these filters.", "empty"));
    inspect();
  }
  $("first").onchange = draw;
  $("tree").onchange = renderDiff;
  for (const button of document.querySelectorAll("[data-mode]")) {
    button.onclick = () => {
      mode = button.dataset.mode;
      for (const b of document.querySelectorAll("[data-mode]"))
        b.setAttribute("aria-pressed", String(button === b));
      draw();
    };
  }
  $("download").onclick = () => {
    if (current < 0) return;
    const data = { base, tips, order: routes[current] };
    const link = el("a");
    link.href = URL.createObjectURL(
      new Blob([JSON.stringify(data, null, 2) + "\n"], { type: "application/json" }),
    );
    link.download = "merge-order-" + num(current) + ".json";
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 5000);
  };
  draw();
})();
