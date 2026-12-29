import { BookOpen, Bug, GitFork, Github } from "lucide-react";
import { SITE } from "../config/site";

export function OpenSource() {
  return (
    <section id="opensource" className="scroll-mt-20 border-b border-border/80 py-14 sm:py-20">
      <div className="mx-auto max-w-6xl px-4 sm:px-6 lg:px-8">
        <div className="rounded-2xl border border-border bg-surface p-6 sm:p-12">
          <div className="grid grid-cols-1 items-center gap-8 lg:grid-cols-12">
            <div className="lg:col-span-7">
              <p className="font-mono text-xs font-semibold uppercase tracking-widest text-amber-accent">
                Open Source · {SITE.licenseName}
              </p>
              <h2 className="mt-2 font-display text-3xl font-bold tracking-tight text-cream sm:text-4xl">
                Built in the open. Contributions welcome.
              </h2>
              <p className="mt-4 text-base leading-relaxed text-muted">
                Aionis is licensed under the GNU Affero General Public License v3.0. Fork the repository, open an issue for bugs or feature requests, or submit a pull request to help shape shared agent memory.
              </p>
            </div>

            <div className="flex flex-col gap-3 lg:col-span-5">
              <a
                href={SITE.repoUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex items-center justify-center gap-2 rounded-lg bg-amber-accent px-5 py-3 text-sm font-semibold text-canvas transition-colors hover:bg-amber-accent/90"
              >
                <Github className="h-4 w-4" />
                <span>Fork on GitHub</span>
              </a>

              <div className="grid grid-cols-1 gap-3 min-[360px]:grid-cols-2">
                <a
                  href={SITE.issuesUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center justify-center gap-2 rounded-lg border border-border whitespace-nowrap bg-elevated px-3 py-2.5 sm:px-4 text-sm font-medium text-cream transition-colors hover:border-amber-accent/50"
                >
                  <Bug className="h-4 w-4 text-amber-accent" />
                  <span>Report Issue</span>
                </a>
                <a
                  href={SITE.contributingUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center justify-center gap-2 rounded-lg border border-border whitespace-nowrap bg-elevated px-3 py-2.5 sm:px-4 text-sm font-medium text-cream transition-colors hover:border-amber-accent/50"
                >
                  <BookOpen className="h-4 w-4 text-teal-accent" />
                  <span>Contributing</span>
                </a>
              </div>

              <div className="flex items-center justify-center gap-2 pt-1 text-xs text-muted lg:justify-start">
                <GitFork className="h-3.5 w-3.5 text-muted" />
                <span>Go 1.26 · Python 3.11+ · TypeScript</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
