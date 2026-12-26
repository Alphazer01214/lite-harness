(() => {
  const zh = document.documentElement.lang === "zh-CN";
  const language = document.querySelector(".language");
  if (language) {
    const page = language.getAttribute("href");
    const syncFragment = () => { language.href = page + location.hash; };
    syncFragment();
    window.addEventListener("hashchange", syncFragment);
  }

  const views = document.querySelectorAll(".tour-switch button");
  views.forEach(button => button.addEventListener("click", () => {
    views.forEach(view => view.setAttribute("aria-pressed", String(view === button)));
    document.querySelectorAll(".tour [data-panel]").forEach(panel => {
      panel.hidden = panel.dataset.panel !== button.dataset.view;
    });
  }));

  const header = document.querySelector(".site-header");
  const nav = document.getElementById("nav");
  const navToggle = document.getElementById("navToggle");

  const onScroll = () => {
    header.classList.toggle("is-scrolled", window.scrollY > 8);
  };

  onScroll();
  window.addEventListener("scroll", onScroll, { passive: true });

  if (nav && navToggle) {
    const closeNav = () => {
      nav.classList.remove("is-open");
      navToggle.setAttribute("aria-expanded", "false");
    };

    navToggle.addEventListener("click", () => {
      const open = nav.classList.toggle("is-open");
      navToggle.setAttribute("aria-expanded", String(open));
    });

    nav.querySelectorAll("a").forEach((link) => {
      link.addEventListener("click", closeNav);
    });

    document.addEventListener("keydown", (event) => {
      if (event.key === "Escape") closeNav();
    });

    window.matchMedia("(min-width: 901px)").addEventListener("change", (event) => {
      if (event.matches) closeNav();
    });
  }

  const themeToggle = document.getElementById("themeToggle");
  if (themeToggle) {
    const themeKey = "liteharness.theme";
    const themeColor = document.getElementById("themeColor");
    const themeMedia = window.matchMedia("(prefers-color-scheme: dark)");

    const readTheme = () => {
      try {
        return localStorage.getItem(themeKey);
      } catch {
        return null;
      }
    };

    const applyTheme = (theme) => {
      const dark = theme === "dark";
      document.documentElement.dataset.theme = dark ? "dark" : "light";
      themeToggle.setAttribute("aria-label", zh ? (dark ? "切换到浅色" : "切换到深色") : (dark ? "Switch to light mode" : "Switch to dark mode"));
      themeToggle.setAttribute("title", zh ? (dark ? "切换到浅色" : "切换到深色") : (dark ? "Switch to light mode" : "Switch to dark mode"));
      themeToggle.setAttribute("aria-pressed", String(dark));
      if (themeColor) {
        themeColor.setAttribute("content", dark ? "#151517" : "#ffffff");
      }
    };

    applyTheme(document.documentElement.dataset.theme === "dark" ? "dark" : "light");

    themeToggle.addEventListener("click", () => {
      const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
      applyTheme(next);
      try {
        localStorage.setItem(themeKey, next);
      } catch {
        // Persisting the choice is optional.
      }
    });

    themeMedia.addEventListener("change", (event) => {
      const stored = readTheme();
      if (stored === "light" || stored === "dark") return;
      applyTheme(event.matches ? "dark" : "light");
    });
  }

  const revealItems = document.querySelectorAll(".reveal");
  if (revealItems.length) {
    document.body.classList.add("reveal-ready");
    if ("IntersectionObserver" in window) {
      const observer = new IntersectionObserver(
        (entries) => {
          entries.forEach((entry) => {
            if (entry.isIntersecting) {
              entry.target.classList.add("is-visible");
              observer.unobserve(entry.target);
            }
          });
        },
        { threshold: 0.12, rootMargin: "0px 0px -8% 0px" }
      );
      revealItems.forEach((item) => observer.observe(item));
    } else {
      revealItems.forEach((item) => item.classList.add("is-visible"));
    }
  }

  const lightbox = document.getElementById("lightbox");
  const lightboxImg = document.getElementById("lightboxImg");
  const lightboxCaption = document.getElementById("lightboxCaption");
  const lightboxClose = document.querySelector(".lightbox-close");

  if (lightbox && lightboxImg && lightboxCaption) {
    const openLightbox = (button) => {
      lightboxImg.src = button.dataset.full;
      lightboxImg.alt = button.querySelector("img").alt;
      lightboxCaption.textContent = button.dataset.caption || "";
      document.body.classList.add("no-scroll");
      lightbox.showModal();
    };

    document.querySelectorAll(".shot-btn").forEach((button) => {
      button.addEventListener("click", () => openLightbox(button));
    });

    const closeLightbox = () => {
      lightbox.close();
      document.body.classList.remove("no-scroll");
      lightboxImg.removeAttribute("src");
    };

    if (lightboxClose) lightboxClose.addEventListener("click", closeLightbox);

    lightbox.addEventListener("click", (event) => {
      if (event.target === lightbox) closeLightbox();
    });

    lightbox.addEventListener("close", () => {
      document.body.classList.remove("no-scroll");
    });
  }

  const tabs = document.querySelectorAll(".tab[data-tab]");
  const terms = document.querySelectorAll(".term[id^=term-]");
  const copyButton = document.querySelector(".copy");

  const setTab = (key) => {
    tabs.forEach((tab) => {
      const active = tab.dataset.tab === key;
      tab.classList.toggle("is-active", active);
      tab.setAttribute("aria-selected", String(active));
    });
    terms.forEach((term) => {
      term.classList.toggle("is-active", term.id === `term-${key}`);
    });
  };

  tabs.forEach((tab) => {
    tab.addEventListener("click", () => setTab(tab.dataset.tab));
  });

  if (copyButton) {
    const original = copyButton.textContent;
    let timer;
    copyButton.addEventListener("click", async () => {
      const activeTerm = document.querySelector(".term.is-active[id^=term-] code");
      if (!activeTerm) return;

      const clone = activeTerm.cloneNode(true);
      clone.querySelectorAll(".prompt").forEach((prompt) => prompt.remove());
      const text = clone.textContent.replace(/\n{3,}/g, "\n\n").trim();

      let copied = true;
      try {
        await navigator.clipboard.writeText(text);
      } catch {
        const textarea = document.createElement("textarea");
        textarea.value = text;
        textarea.className = "copy-fallback";
        textarea.setAttribute("readonly", "");
        document.body.appendChild(textarea);
        textarea.select();
        try { copied = document.execCommand("copy"); }
        catch { copied = false; }
        finally { textarea.remove(); }
      }

      clearTimeout(timer);
      copyButton.textContent = copied ? (zh ? "已复制" : "Copied") : (zh ? "复制失败" : "Copy failed");
      timer = window.setTimeout(() => {
        copyButton.textContent = original;
      }, 1600);
    });
  }

  const desktop = window.matchMedia("(min-width: 821px)");

  document.querySelectorAll(".workbench-shell").forEach((workbench) => {
    const chatScroll = workbench.querySelector(".chat-scroll");
    const railBody = workbench.querySelector(".rail-body");
    const stages = Array.from(workbench.querySelectorAll(".stage[data-stage]"));
    const artifacts = Array.from(workbench.querySelectorAll(".artifact[data-stage]"));

    if (chatScroll && stages.length && artifacts.length && "IntersectionObserver" in window) {
      let activeStage = "";

      const revealArtifact = (artifact) => {
        if (!railBody) return;
        const box = artifact.getBoundingClientRect();
        const view = railBody.getBoundingClientRect();
        if (box.top < view.top) railBody.scrollBy({ top: box.top - view.top - 10, behavior: "smooth" });
        else if (box.bottom > view.bottom) railBody.scrollBy({ top: box.bottom - view.bottom + 10, behavior: "smooth" });
      };

      const setActive = (key) => {
        if (!desktop.matches || key === activeStage) return;
        activeStage = key;
        artifacts.forEach((artifact) => {
          const active = artifact.dataset.stage === key;
          artifact.classList.toggle("is-active", active);
          if (active) revealArtifact(artifact);
        });
      };

      const observer = new IntersectionObserver(
        (entries) => {
          entries.forEach((entry) => {
            if (entry.isIntersecting) setActive(entry.target.dataset.stage);
          });
        },
        { root: chatScroll, threshold: 0.3, rootMargin: "-8% 0px -58% 0px" }
      );

      stages.forEach((stage) => observer.observe(stage));
      setActive(stages[0].dataset.stage);
    }
  });
})();

document.querySelectorAll(".demo-player").forEach(player => {
  const video = player.querySelector("video");
  document.querySelector('a[href="#demo"]')?.addEventListener("click", () => {
    video.play().catch(() => video.focus());
  });
  const chapters = Array.from(player.querySelectorAll("[data-time]"));
  chapters.forEach(button => button.addEventListener("click", () => {
    player.scrollIntoView({ block: "start", behavior: "instant" });
    video.currentTime = Number(button.dataset.time);
    video.play().catch(() => video.focus());
  }));
  video.addEventListener("timeupdate", () => {
    const current = chapters.filter(item => Number(item.dataset.time) <= video.currentTime).pop();
    for (const item of chapters) {
      if (item === current) item.setAttribute("aria-current", "true");
      else item.removeAttribute("aria-current");
    }
  });
});
