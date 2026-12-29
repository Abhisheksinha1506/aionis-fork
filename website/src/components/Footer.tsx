import { Github, Mail, Triangle } from "lucide-react";
import { SITE } from "../config/site";

export function Footer() {
  const year = new Date().getFullYear();

  return (
    <footer id="contact" className="scroll-mt-20 bg-canvas py-14">
      <div className="mx-auto max-w-6xl px-4 sm:px-6 lg:px-8">
        <div className="flex flex-col justify-between gap-8 border-b border-border pb-10 md:flex-row md:items-center">
          <div>
            <div className="flex items-center gap-2.5">
              <img
                src="/logo.png"
                alt="Aionis logo"
                width={24}
                height={24}
                className="h-6 w-6 rounded object-contain"
              />
              <span className="font-display text-lg font-semibold text-cream">
                {SITE.name}
              </span>
            </div>
            <p className="mt-2 max-w-md text-sm text-muted">
              Get in touch with questions, security reports, or collaboration ideas.
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-3 md:shrink-0 md:flex-nowrap">
            <a
              href={`mailto:${SITE.contactEmail}`}
              className="inline-flex items-center gap-2 rounded-lg border border-border bg-surface px-4 py-2.5 text-sm font-medium text-cream transition-colors hover:border-amber-accent/60 hover:bg-elevated"
            >
              <Mail className="h-4 w-4 text-amber-accent" />
              <span>{SITE.contactEmail}</span>
            </a>

            <a
              href={SITE.repoUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-2 rounded-lg border border-border bg-surface px-4 py-2.5 text-sm font-medium text-muted transition-colors hover:text-cream"
            >
              <Github className="h-4 w-4" />
              <span>GitHub</span>
            </a>
          </div>
        </div>

        <div className="mt-8 flex flex-col items-start justify-between gap-4 text-xs text-muted sm:flex-row sm:items-center">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span>© {year} {SITE.name}.</span>
            <a
              href={SITE.licenseUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="py-2 underline decoration-border underline-offset-4 hover:text-cream"
            >
              {SITE.licenseName}
            </a>
            <a
              href={SITE.docsUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="py-2 hover:text-cream"
            >
              API Reference
            </a>
          </div>

          <a
            href="https://vercel.com"
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1.5 rounded-md border border-border bg-surface px-2.5 py-2 font-medium text-muted transition-colors hover:text-cream"
          >
            <Triangle className="h-3 w-3 fill-current text-cream" />
            <span>Deployed on Vercel</span>
          </a>
        </div>
      </div>
    </footer>
  );
}
