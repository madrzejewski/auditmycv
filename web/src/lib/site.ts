// Site-wide settings. The donation and repository links come from the build
// environment (PUBLIC_DONATE_URL, PUBLIC_REPO_URL): empty means hidden.
export const donateUrl: string = import.meta.env.PUBLIC_DONATE_URL ?? "";
export const repoUrl: string = import.meta.env.PUBLIC_REPO_URL ?? "https://github.com/madrzejewski/auditmycv";

export const author = {
  name: "Alexis Madrzejewski",
  url: "https://madrzejewski.com",
  article: {
    fr: "https://madrzejewski.com/articles/creer-cv-elegant-latex-moderncv/",
    en: "https://madrzejewski.com/en/articles/elegant-cv-latex-moderncv/",
  },
} as const;
