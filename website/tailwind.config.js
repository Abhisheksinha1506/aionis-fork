/** @type {import('tailwindcss').Config} */
export default {
  content: ["./index.html", "./src/**/*.{js,ts,jsx,tsx}"],
  theme: {
    extend: {
      colors: {
        canvas: "#090B0F",
        surface: "#0F131A",
        elevated: "#151B24",
        border: "#1F2733",
        cream: "#F3EFE6",
        muted: "#94A0B2",
        amber: {
          accent: "#E2A856",
          soft: "rgba(226, 168, 86, 0.14)",
        },
        teal: {
          accent: "#4FD1C5",
        },
      },
      fontFamily: {
        sans: ['"Plus Jakarta Sans"', "system-ui", "sans-serif"],
        display: ['"Space Grotesk"', "system-ui", "sans-serif"],
        mono: ['"JetBrains Mono"', "ui-monospace", "SFMono-Regular", "monospace"],
      },
    },
  },
  plugins: [],
};
