// Labels of the job families and keyword kinds of the catalogue
// (backend/internal/skills/catalog.txt).
import type { Lang } from "./routes";

export const families = {
  fr: {
    tech: "Informatique et développement",
    data: "Data et IA",
    design: "Design et création",
    marketing: "Marketing et communication",
    sales: "Commerce et relation client",
    finance: "Finance et comptabilité",
    hr: "Ressources humaines",
    legal: "Juridique",
    health: "Santé",
    engineering: "Ingénierie et industrie",
    construction: "BTP et immobilier",
    logistics: "Logistique et achats",
    education: "Enseignement et recherche",
    admin: "Administration et support",
    hospitality: "Hôtellerie, restauration, tourisme",
    other: "Autre / généraliste",
  },
  en: {
    tech: "Software and IT",
    data: "Data and AI",
    design: "Design and creative",
    marketing: "Marketing and communication",
    sales: "Sales and customer relations",
    finance: "Finance and accounting",
    hr: "Human resources",
    legal: "Legal",
    health: "Healthcare",
    engineering: "Engineering and industry",
    construction: "Construction and real estate",
    logistics: "Logistics and purchasing",
    education: "Teaching and research",
    admin: "Administration and support",
    hospitality: "Hospitality and tourism",
    other: "Other / general",
  },
} as const satisfies Record<Lang, Record<string, string>>;

export type Family = keyof (typeof families)["fr"];

export const kinds: Record<Lang, Record<string, string>> = {
  fr: {
    language: "Langage", framework: "Framework", library: "Bibliothèque", database: "Base de données", cloud: "Cloud",
    devops: "Infra et DevOps", os: "Système", tool: "Outil", method: "Méthode", management: "Management", data: "Data",
    design: "Design", office: "Bureautique", marketing: "Marketing", sales: "Commerce", finance: "Finance", hr: "RH",
    legal: "Juridique", health: "Santé", engineering: "Ingénierie", construction: "BTP", logistics: "Logistique",
    education: "Enseignement", admin: "Administration", hospitality: "Hôtellerie", soft: "Savoir-être",
    spoken: "Langue", certification: "Certification",
  },
  en: {
    language: "Language", framework: "Framework", library: "Library", database: "Database", cloud: "Cloud",
    devops: "Infra and DevOps", os: "Operating system", tool: "Tool", method: "Method", management: "Management",
    data: "Data", design: "Design", office: "Office", marketing: "Marketing", sales: "Sales", finance: "Finance",
    hr: "HR", legal: "Legal", health: "Healthcare", engineering: "Engineering", construction: "Construction",
    logistics: "Logistics", education: "Teaching", admin: "Administration", hospitality: "Hospitality",
    soft: "Soft skill", spoken: "Language", certification: "Certification",
  },
};

export function familyLabel(lang: Lang, f: string): string {
  return (families[lang] as Record<string, string>)[f] ?? f;
}
