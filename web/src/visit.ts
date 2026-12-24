/** What a visit of a public CV tells its owner: how long, how far, what was seen and clicked. It is
 * sent after 45 seconds and once more when the visitor leaves; the server keeps the last one. */
export function trackVisit(unit: string, post: (path: string, body: object) => void) {
  const path = `/api/v1/pwbunits/${unit}/`;
  post(`${path}track/`, { source: "web", referrer: document.referrer });

  const started = Date.now();
  const sections = new Set<string>();
  const links = new Set<string>();
  let depth = 0;
  let pdf = false;
  let email = false;
  let phone = false;
  let left = false;

  function scrolled() {
    const page = document.documentElement;
    const room = page.scrollHeight - page.clientHeight;
    const percent = room <= 0 ? 100 : Math.round((scrollY / room) * 100);
    depth = Math.max(depth, Math.min(percent, 100));
  }
  addEventListener("scroll", scrolled, { passive: true });
  scrolled(); // a page without a scrollbar is seen completely

  const observer = new IntersectionObserver(
    (entries) => {
      for (const { isIntersecting, target } of entries) {
        const name = (target as HTMLElement).dataset.section;
        if (isIntersecting && name) sections.add(name);
      }
    },
    { threshold: 0.3 },
  );
  for (const section of document.querySelectorAll("[data-section]")) observer.observe(section);

  document.addEventListener(
    "click",
    (e) => {
      const link = (e.target as Element).closest("a");
      if (!link) return;
      const { href } = link;
      let file = "";
      try {
        file = new URL(href, location.href).pathname.toLowerCase();
      } catch {
        // not an address
      }
      if (link.download || href.includes("fl_attachment") || file.endsWith(".pdf")) pdf = true;
      if (href.startsWith("mailto:")) email = true;
      if (href.startsWith("tel:")) phone = true;
      const text = link.textContent!.trim().slice(0, 100);
      if (text && links.size < 20) links.add(text);
    },
    true,
  );

  function report() {
    let session = sessionStorage.getItem("pwb_session");
    if (!session) sessionStorage.setItem("pwb_session", (session = crypto.randomUUID()));
    const connection: string | undefined = (navigator as any).connection?.effectiveType;
    return {
      session_id: session,
      referrer: document.referrer,
      page_url: location.href,
      time_on_page: Math.round((Date.now() - started) / 1000),
      scroll_depth: depth,
      screen_width: screen.width,
      screen_height: screen.height,
      viewport_width: innerWidth,
      viewport_height: innerHeight,
      language: navigator.language,
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
      color_scheme: matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light",
      connection_type: /^([432]|slow-2)g$/.test(connection!) ? connection : "unknown",
      pdf_downloaded: pdf,
      email_clicked: email,
      phone_clicked: phone,
      links_clicked: [...links],
      sections_viewed: [...sections],
    };
  }
  addEventListener("pagehide", () => {
    if (left) return;
    left = true;
    navigator.sendBeacon(
      `${path}track-engagement/`,
      new Blob([JSON.stringify(report())], { type: "application/json" }),
    );
  });
  setTimeout(() => left || post(`${path}track-engagement/`, report()), 45_000);
}
