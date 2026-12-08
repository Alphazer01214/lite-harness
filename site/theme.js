// Runs before the stylesheet so the first paint already matches the chosen theme.
(function () {
  var key = "liteharness.theme";
  var stored = null;
  try {
    stored = localStorage.getItem(key);
  } catch (error) {
    stored = null;
  }
  var prefersDark = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
  var dark = stored === "dark" || (stored !== "light" && prefersDark);
  document.documentElement.dataset.theme = dark ? "dark" : "light";
  var meta = document.getElementById("themeColor");
  if (meta) {
    meta.setAttribute("content", dark ? "#151517" : "#ffffff");
  }
})();
