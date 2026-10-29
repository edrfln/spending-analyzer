/** @type {import('tailwindcss').Config} */
export default {
  content: [
    "./index.html",
    "./src/**/*.{js,ts,jsx,tsx}",
  ],
  theme: {
    extend: {
      colors: {
        paper: "var(--paper)",
        sheet: "var(--sheet)",
        ink: "var(--ink)",
        "ink-2": "var(--ink-2)",
        line: "var(--line)",
        press: "var(--press)",
        focus: "var(--focus)",
        pos: "var(--pos)",
        neg: "var(--neg)",
        category: {
          food: "var(--c-food)",
          groc: "var(--c-groc)",
          shop: "var(--c-shop)",
          trans: "var(--c-trans)",
          bills: "var(--c-bills)",
          ent: "var(--c-ent)",
          pets: "var(--c-pets)",
          people: "var(--c-people)",
          paylater: "var(--c-paylater)",
        },
      },
      fontFamily: {
        display: "var(--display)",
        body: "var(--body)",
      },
    },
  },
  plugins: [],
};

