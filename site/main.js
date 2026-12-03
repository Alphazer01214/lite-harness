(() => {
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

    window.matchMedia("(min-width: 761px)").addEventListener("change", (event) => {
      if (event.matches) closeNav();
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
  const terms = document.querySelectorAll(".term");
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
    copyButton.addEventListener("click", async () => {
      const activeTerm = document.querySelector(".term.is-active code");
      if (!activeTerm) return;

      const clone = activeTerm.cloneNode(true);
      clone.querySelectorAll(".prompt").forEach((prompt) => prompt.remove());
      const text = clone.textContent.replace(/\n{3,}/g, "\n\n").trim();

      try {
        await navigator.clipboard.writeText(text);
      } catch {
        const textarea = document.createElement("textarea");
        textarea.value = text;
        textarea.className = "copy-fallback";
        textarea.setAttribute("readonly", "");
        document.body.appendChild(textarea);
        textarea.select();
        document.execCommand("copy");
        textarea.remove();
      }

      const original = copyButton.textContent;
      copyButton.textContent = "已复制";
      window.setTimeout(() => {
        copyButton.textContent = original;
      }, 1600);
    });
  }
})();
