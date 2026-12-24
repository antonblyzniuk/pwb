// A part of every page's HTML: the theme has to be there before the first paint.
(function () {
  var saved = localStorage.getItem("theme");
  if (saved === "dark" || (!saved && matchMedia("(prefers-color-scheme: dark)").matches))
    document.documentElement.classList.add("dark");
})();
