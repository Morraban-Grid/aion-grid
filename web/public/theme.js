// Applies the theme the person picked, or the one of the system (ADR-0139).
(function () {
  var picked = null;
  try {
    picked = localStorage.getItem('aion-theme');
  } catch {
    // The storage cannot be used: the system decides.
  }
  var dark =
    picked === 'dark' || (picked !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.classList.toggle('dark', dark);
})();
