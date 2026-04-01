/** @type {import('tailwindcss').Config} */
module.exports = {
  content: ['./templates/**/*.html'],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        bg:          '#09090b',
        surface:     '#111113',
        'surface-2': '#1c1c1f',
        'surface-3': '#28282c',
        red:         '#e11d48',
        'red-hover':  '#be1239',
        live:        '#ff453a',
      },
      fontFamily: {
        sans: ['Inter', 'system-ui', 'sans-serif'],
        mono: ['JetBrains Mono', 'Fira Code', 'monospace'],
      },
    },
  },
  safelist: [
    'badge-live',
    'badge-final',
    'badge-preview',
    'badge-delayed',
  ],
  plugins: [],
}
