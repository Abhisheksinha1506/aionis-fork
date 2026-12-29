import { useState } from "react";
import { ArrowRight, Check, Copy, Star, Terminal } from "lucide-react";
import { SITE } from "../config/site";

export function Hero() {
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(SITE.installCommand);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };

  return (
    <section className="relative overflow-hidden border-b border-border/80 bg-grid-subtle">
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-0 h-72 bg-gradient-to-b from-amber-accent/[0.06] to-transparent"
      />

      <div className="relative mx-auto max-w-6xl px-4 pb-14 pt-12 sm:pb-20 sm:px-6 sm:pt-24 lg:px-8">
        <div className="mx-auto max-w-3xl text-center">
          <div className="mb-6 inline-flex items-center gap-2 rounded-full border border-border bg-surface/90 px-3 sm:px-3.5 py-1 text-xs font-medium text-muted">
            <span className="h-1.5 w-1.5 rounded-full bg-teal-accent" />
            <span>Open-Source · Go + Python · pgvector + Neo4j</span>
          </div>

          <h1 className="font-display text-4xl font-bold tracking-tight text-cream sm:text-5xl lg:text-6xl">
            Shared memory for{" "}
            <span className="text-amber-accent">AI agents</span>
          </h1>

          <p className="mx-auto mt-5 max-w-2xl text-base leading-relaxed text-muted sm:text-lg">
            {SITE.description}
          </p>

          <div className="mt-8 flex flex-col items-center justify-center gap-3 sm:flex-row">
            <a
              href="#quickstart"
              className="inline-flex w-full items-center justify-center gap-2 rounded-lg bg-amber-accent px-5 py-3 text-sm sm:py-2.5 font-semibold text-canvas transition-colors hover:bg-amber-accent/90 sm:w-auto"
            >
              <span>Get Started</span>
              <ArrowRight className="h-4 w-4" />
            </a>

            <a
              href={SITE.repoUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex w-full items-center justify-center gap-2 rounded-lg border border-border bg-surface px-5 py-3 text-sm sm:py-2.5 font-semibold text-cream transition-colors hover:border-amber-accent/50 hover:bg-elevated sm:w-auto"
            >
              <Star className="h-4 w-4 text-amber-accent" />
              <span>Star on GitHub</span>
            </a>
          </div>

          <div className="mx-auto mt-7 max-w-2xl">
            <div className="flex items-center justify-between gap-3 rounded-xl border border-border bg-surface/95 px-4 py-2.5 text-left shadow-lg">
              <div className="flex min-w-0 items-center gap-2.5">
                <Terminal className="h-4 w-4 shrink-0 text-amber-accent" />
                <code className="truncate font-mono text-xs text-cream/90 sm:text-sm">
                  {SITE.installCommand}
                </code>
              </div>
              <button
                type="button"
                onClick={handleCopy}
                aria-label="Copy installation command"
                className="inline-flex shrink-0 items-center gap-1.5 rounded-md border border-border bg-elevated px-2.5 py-2 text-xs font-medium text-muted transition-colors hover:text-cream"
              >
                {copied ? (
                  <>
                    <Check className="h-3.5 w-3.5 text-teal-accent" />
                    <span className="text-teal-accent">Copied</span>
                  </>
                ) : (
                  <>
                    <Copy className="h-3.5 w-3.5" />
                    <span>Copy</span>
                  </>
                )}
              </button>
            </div>
          </div>
        </div>

        {/* Visual Demo Mockup */}
        <div id="demo" className="mx-auto mt-10 max-w-5xl sm:mt-14 scroll-mt-24">
          <div className="overflow-hidden rounded-2xl border border-border bg-surface shadow-2xl">
            <div className="flex items-center gap-3 border-b border-border bg-elevated/80 sm:justify-between px-4 py-3">
              <div className="flex shrink-0 items-center gap-2">
                <span className="h-3 w-3 rounded-full bg-[#FF5F56]/80" />
                <span className="h-3 w-3 rounded-full bg-[#FFBD2E]/80" />
                <span className="h-3 w-3 rounded-full bg-[#27C93F]/80" />
              </div>
              <span className="truncate font-mono text-xs text-muted">
                aionis multi-agent session demo
              </span>
              <span className="hidden rounded border border-border bg-surface px-2 py-0.5 font-mono text-xs text-teal-accent sm:inline">
                :8080 · :8092
              </span>
            </div>

            <div className="relative aspect-[390/636] w-full bg-canvas bg-[url(/demo-mobile-poster.jpg)] bg-cover sm:aspect-[800/524] sm:bg-[url(/demo-poster.jpg)]">
              <video
                autoPlay
                loop
                muted
                playsInline
                aria-label="Aionis demo: a researcher agent stores three messages in a shared session. A writer agent searches for release date and finds the message The launch moved to 14 March. The writer has read-only access, so its attempt to store a message is refused."
                className="h-full w-full object-cover"
              >
                <source src="/demo-mobile.mp4" type="video/mp4" media="(max-width: 639px)" />
                <source src="/demo.mp4" type="video/mp4" />
                <img
                  src="/demo.gif"
                  alt="Aionis demo: a researcher agent stores three messages in a shared session. A writer agent searches for release date and finds the message The launch moved to 14 March. The writer has read-only access, so its attempt to store a message is refused."
                  className="h-full w-full object-contain"
                />
              </video>
            </div>
          </div>

          <p className="mt-3 text-center text-xs text-muted sm:text-sm">
            The messages, scores and error come from a real Aionis server. Messages are embedded in{" "}
            <span className="font-mono text-cream/90">pgvector</span>, and entities go to{" "}
            <span className="font-mono text-cream/90">Neo4j</span>.
          </p>
        </div>
      </div>
    </section>
  );
}
