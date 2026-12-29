# Aionis Landing Page

Responsive dark-theme landing page for **Aionis**, built with React, Vite, TypeScript, and Tailwind CSS.

## Local Development

```bash
cd website
npm install
npm run dev
```

## Production Build

```bash
npm run build
npm run preview
```

## Automatic Deployment on Vercel

This directory is pre-configured for zero-configuration Git deployments on Vercel via `vercel.json`:

1. Import the `aionis-fork` repository in the Vercel dashboard.
2. Set **Root Directory** to `website` (leave Framework Preset as **Vite**).
3. Deploy. Every subsequent push to the `main` branch automatically triggers a production Vercel build (`npm run build` -> `dist/`), and pull requests automatically receive preview deployments.

## Customization

Edit `src/config/site.ts` to update the contact email (`contactEmail`), repository URLs, or quick-install command.
