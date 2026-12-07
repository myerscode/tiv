// tiv report interactions: chip filters, search, module sidebar.
// Shares filter state with the graph via window.tivSetHiddenActions.
(function () {
  const hiddenActions = new Set();
  let moduleFilter = "";

  const search = document.getElementById("search");
  const chips = document.querySelectorAll("button.chip[data-action]");
  const moduleLinks = document.querySelectorAll(".module-link[data-module-filter]");

  function applyFilters() {
    const query = (search && search.value ? search.value : "").toLowerCase();

    document.querySelectorAll(".card[data-address]").forEach((card) => {
      const byAction = card.dataset.action && hiddenActions.has(card.dataset.action);
      const byQuery = query && !card.dataset.address.toLowerCase().includes(query);
      card.classList.toggle("hidden", !!(byAction || byQuery));
    });

    document.querySelectorAll(".module[data-module]").forEach((section) => {
      const byModule = moduleFilter && section.dataset.module !== moduleFilter;
      const empty = !section.querySelector(".card[data-address]:not(.hidden)");
      section.classList.toggle("hidden", !!(byModule || empty));
    });

    // The Affected list goes with its chip: hidden with it, rather than left
    // as a heading over nothing.
    const affected = document.getElementById("affected-list");
    if (affected) {
      affected.classList.toggle("hidden", hiddenActions.has("no-op"));
    }

    if (window.tivSetHiddenActions) {
      window.tivSetHiddenActions([...hiddenActions]);
    }
    announce();
  }

  // announce tells screen reader users how many resources the filters leave,
  // once typing pauses, so each keystroke does not interrupt them.
  const status = document.getElementById("filter-status");
  let announceTimer;
  function announce() {
    if (!status) return;
    clearTimeout(announceTimer);
    announceTimer = setTimeout(() => {
      const cards = document.querySelectorAll(".card[data-address]");
      const shown = [...cards].filter((card) => !card.classList.contains("hidden") && !card.closest(".hidden")).length;
      status.textContent = `${shown} of ${cards.length} resources shown`;
    }, 500);
  }

  chips.forEach((chip) => {
    chip.addEventListener("click", () => {
      const action = chip.dataset.action;
      if (hiddenActions.has(action)) {
        hiddenActions.delete(action);
      } else {
        hiddenActions.add(action);
      }
      chip.classList.toggle("off", hiddenActions.has(action));
      chip.setAttribute("aria-pressed", String(!hiddenActions.has(action)));
      applyFilters();
    });
  });

  if (search) {
    search.addEventListener("input", applyFilters);
  }

  moduleLinks.forEach((link) => {
    link.addEventListener("click", () => {
      moduleFilter = link.dataset.moduleFilter;
      moduleLinks.forEach((other) => other.classList.toggle("active", other === link));
      applyFilters();
    });
  });

  if (moduleLinks.length) {
    moduleLinks[0].classList.add("active");
  }

  // Dependency links inside cards jump to (and open) the target card.
  document.addEventListener("click", (event) => {
    const link = event.target.closest(".dep-link");
    if (!link) return;
    const card = document.getElementById(link.dataset.target);
    if (!card) return;
    card.classList.remove("hidden");
    card.open = true;
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    card.scrollIntoView({ behavior: reduceMotion ? "auto" : "smooth", block: "center" });
    card.classList.add("flash");
    setTimeout(() => card.classList.remove("flash"), 1500);
  });
})();
