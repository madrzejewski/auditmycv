// Pictograms of the Penpot library ("Pictogrammes"), redrawn on a 24 px grid.
// Stroke-only, coloured with currentColor so each use picks its token.
// Shared by the Astro <Icon> and the React <Icon> of the islands.

export const icons = {
  arrow: "M3 12h17M13 5l7 7-7 7",
  check: "M4 12l5 5L20 6",
  order: "M7 3v17M3 16l4 4 4-4M14 5h7M14 10h5M14 15h3",
  layers: "M2 8l10-5 10 5-10 5L2 8M3 12l9 5 9-5M3 16l9 5 9-5",
  info: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18M12 11v5M12 7v.1",
  file: "M5 2h10l4 4v16H5V2M14 2v5h5M8 12h8M8 16h6",
  upload: "M12 16V3M7 8l5-5 5 5M3 15v6h18v-6",
  warning: "M12 3l10 17H2L12 3M12 9v4M12 16v.1",
  lock: "M6 10h12a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2M8 10V7a4 4 0 0 1 8 0v3M12 14v3",
  close: "M5 5l14 14M19 5L5 19",
  menu: "M3 5h18M3 12h18M3 19h18",
} as const;

export type IconName = keyof typeof icons;
