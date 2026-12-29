import { useState } from "react";
import { Github, Menu, X } from "lucide-react";
import { SITE } from "../config/site";

const NAV_LINKS = [
  { label: "Features", href: "#features" },
  { label: "Demo", href: "#demo" },
  { label: "Documentation", href: "#quickstart" },
  { label: "Contact", href: "#contact" },
];

export function Navbar() {
  const [mobileOpen, setMobileOpen] = useState(false);

  return (
    <header className="sticky top-0 z-50 border-b border-border/80 bg-canvas/85 backdrop-blur-md">
      <div className="mx-auto flex h-16 max-w-6xl items-center justify-between px-4 sm:px-6 lg:px-8">
        <a
          href="#"
          className="flex items-center gap-2.5 text-cream transition-opacity hover:opacity-90"
        >
          <img
            src="/logo.png"
            alt="Aionis logo"
            width={28}
            height={28}
            className="h-7 w-7 rounded object-contain"
          />
          <span className="font-display text-lg font-semibold tracking-tight">
            {SITE.name}
          </span>
        </a>

        <nav
          aria-label="Primary navigation"
          className="hidden items-center gap-7 md:flex"
        >
          {NAV_LINKS.map((link) => (
            <a
              key={link.href}
              href={link.href}
              className="py-2 text-sm font-medium text-muted transition-colors hover:text-cream"
            >
              {link.label}
            </a>
          ))}
        </nav>

        <div className="hidden items-center gap-3 md:flex">
          <a
            href={SITE.repoUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-2 rounded-lg border border-border bg-surface px-3.5 py-2 text-sm font-medium text-cream transition-colors hover:border-amber-accent/60 hover:bg-elevated"
          >
            <Github className="h-4 w-4 text-amber-accent" />
            <span>View on GitHub</span>
          </a>
        </div>

        <button
          type="button"
          onClick={() => setMobileOpen((prev) => !prev)}
          aria-expanded={mobileOpen}
          aria-label={mobileOpen ? "Close menu" : "Open menu"}
          className="inline-flex items-center justify-center rounded-lg border border-border bg-surface p-2.5 text-muted hover:text-cream md:hidden"
        >
          {mobileOpen ? <X className="h-5 w-5" /> : <Menu className="h-5 w-5" />}
        </button>
      </div>

      {mobileOpen && (
        <div className="border-t border-border max-h-[calc(100dvh-4rem)] overflow-y-auto bg-surface px-4 py-4 md:hidden">
          <nav className="flex flex-col gap-1">
            {NAV_LINKS.map((link) => (
              <a
                key={link.href}
                href={link.href}
                onClick={() => setMobileOpen(false)}
                className="rounded-md px-2 py-3 text-sm font-medium text-muted hover:bg-elevated hover:text-cream"
              >
                {link.label}
              </a>
            ))}
            <a
              href={SITE.repoUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="mt-2 inline-flex items-center justify-center gap-2 rounded-lg border border-border bg-elevated px-3.5 py-3 text-sm font-medium text-cream"
            >
              <Github className="h-4 w-4 text-amber-accent" />
              <span>View on GitHub</span>
            </a>
          </nav>
        </div>
      )}
    </header>
  );
}
