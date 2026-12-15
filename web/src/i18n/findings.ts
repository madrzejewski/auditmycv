// Titles and advice of the report's findings, by stable code (engine 2.2+:
// analyzer/codes.py for the readability checks, analyzer/advice.py for the
// writing advice). The engine's English text stays the fallback for an
// unknown code. The samples (evidence) are shown as extracted, untranslated.
import type { Lang } from "./routes";

type P = Record<string, string>;
type Entry = { t: (p: P) => string; a?: string | ((p: P) => string) };

export const sectionNames: Record<Lang, P> = {
  fr: { experience: "expérience", education: "formation", skills: "compétences" },
  en: { experience: "experience", education: "education", skills: "skills" },
};
export const personalNames: Record<Lang, P> = {
  fr: { birth: "date de naissance", age: "âge", family: "situation familiale", nationality: "nationalité" },
  en: { birth: "date of birth", age: "age", family: "family status", nationality: "nationality" },
};
const list = (names: P, raw = "") =>
  raw
    .split(/[,\s]+/)
    .filter(Boolean)
    .map((x) => names[x] ?? x)
    .join(", ");

const fr: Record<string, Entry> = {
  // --- readability (can the text be read?) ---------------------------------------
  "text_layer.missing": { t: () => "Presque aucun texte dans le PDF", a: "Le PDF est probablement une image (scan, export en image) : un ATS n’y lit rien, ou passe par une reconnaissance de caractères approximative. Exportez le CV depuis votre traitement de texte en PDF « texte »." },
  "text_layer.ok": { t: (p) => `Le PDF contient du texte (${p.chars} caractères)` },
  "extractors.failed": { t: () => "Un extracteur n’a pas pu lire le fichier", a: "Certains logiciels n’arriveront pas à ouvrir ce PDF. Réexportez-le avec un autre outil ou en PDF/A." },
  "extractors.ok": { t: (p) => `${p.count} extracteurs ont lu le fichier` },
  "pages.many": { t: (p) => `${p.pages} pages`, a: "Au-delà de deux pages, le CV est survolé et les ATS tronquent parfois la lecture." },
  "pages.ok": { t: (p) => `${p.pages} page${p.pages === "1" ? "" : "s"}` },
  "fonts.problem": { t: () => "Polices problématiques", a: "Des polices non incorporées ou sans table Unicode rendent certains caractères illisibles. Incorporez les polices à l’export (PDF/A) ou changez de police." },
  "fonts.ok": { t: (p) => `Polices incorporées, avec table Unicode (${p.count})` },
  "characters.unreadable": { t: () => "Caractères illisibles (�)", a: "Des caractères sans signification connue : souvent un emoji ou un symbole absent de la police. Remplacez-les par du texte." },
  "characters.icons": { t: () => "Icônes extraites en caractères sans sens", a: "Les polices d’icônes (Font Awesome…) n’ont pas de caractère standard : chaque extracteur improvise. Écrivez le mot (« E-mail : ») à côté ou à la place de l’icône." },
  "characters.ok": { t: () => "Aucune icône ni caractère inconnu dans le texte" },
  "ligatures.found": { t: () => "Ligatures extraites en un seul caractère", a: "« ﬁ » au lieu de « fi » : « certiﬁcation » ne correspond plus au mot-clé « certification ». Désactivez les ligatures ou changez de police." },
  "ligatures.ok": { t: () => "Aucun caractère de ligature" },
  "bullets.detached": { t: () => "Puces détachées de leur texte", a: "La puce est lue seule sur sa ligne. Un analyseur ligne par ligne voit des lignes qui ne veulent rien dire : utilisez un tiret simple." },
  "bullets.ok": { t: () => "Les puces restent avec leur texte" },
  "contact.email_missing": { t: () => "Aucune adresse e-mail trouvée", a: "Aucun extracteur ne trouve d’e-mail : il est peut-être dans une image, un en-tête ou cassé par une icône. Écrivez-le en clair, dans le corps du document." },
  "contact.phone_missing": { t: () => "Aucun numéro de téléphone trouvé", a: "Écrivez le numéro en clair, au format 06 12 34 56 78 ou +33 6 12 34 56 78." },
  "contact.email_partial": { t: (p) => `L’e-mail n’est trouvé que par certains extracteurs (${p.extractors})`, a: "Selon le logiciel, il sera lu ou non. Évitez les icônes et les en-têtes autour de l’adresse." },
  "contact.phone_partial": { t: (p) => `Le téléphone n’est trouvé que par certains extracteurs (${p.extractors})`, a: "Selon le logiciel, il sera lu ou non. Évitez les icônes et les espacements inhabituels." },
  "contact.email_ok": { t: () => "L’adresse e-mail est trouvée" },
  "contact.phone_ok": { t: () => "Le numéro de téléphone est trouvé" },
  "sections.missing": { t: (p) => `Titres de rubrique habituels absents : ${list(sectionNames.fr, p.sections)}`, a: "Les ATS cherchent les mots habituels, seuls sur leur ligne : Expérience, Formation, Compétences. « Mon parcours » n’en fait pas partie." },
  "sections.ok": { t: () => "Titres de rubrique habituels trouvés" },
  "sections.order": { t: () => "Les extracteurs lisent les rubriques dans des ordres différents", a: "Colonnes ou blocs flottants : chaque logiciel reconstruit la page à sa façon. Une seule colonne évite ce problème." },
  "label_columns.apart": { t: () => "Libellés lus à part de leurs valeurs", a: "Une colonne d’éléments courts (libellés, lieux, dates) est lue d’un bloc, puis les valeurs : rien ne relie « Ansible, Git » à « Automatisation ». Écrivez-les sur la même ligne : « Automatisation : Ansible, Git »." },
  "label_columns.ok": { t: () => "Les libellés restent à côté de leurs valeurs" },
  "dates.none": { t: () => "Aucune date trouvée", a: "Un ATS reconstruit le parcours à partir des dates de chaque poste. Indiquez-les, au format 01/2020 – 06/2024 ou 2020 – 2024." },
  "dates.mixed": { t: () => "Plusieurs formats de date", a: "Choisissez un format et gardez-le partout : « 2020 – 2024 » ou « 01/2020 – 06/2024 »." },
  "dates.ok": { t: (p) => `Un seul format de date${p.count ? ` (${p.count} dates)` : ""}` },
  "metadata.no_title": { t: () => "Le PDF n’a pas de titre", a: "Certains ATS et tous les lecteurs PDF l’affichent. Renseignez-le dans les propriétés du document : « Prénom Nom – CV »." },
  "metadata.ok": { t: () => "Propriétés du PDF renseignées" },
  "profile.undated": { t: (p) => `${p.count} poste(s) trouvé(s) sans leurs dates`, a: "L’analyseur trouve les postes, mais pas les dates à côté : elles sont lues ailleurs, souvent dans une colonne séparée. Mettez les dates sur la ligne de l’intitulé ou de l’entreprise." },
  "profile.completeness": { t: (p) => `Fiche candidat : ${p.percent} % des champs habituels remplis`, a: "La fiche qu’un ATS remplit depuis votre CV : nom, coordonnées, postes datés, formations, compétences. Ce qu’il ne sait pas placer n’est pas perdu, mais n’est pas dans les champs sur lesquels les recruteurs filtrent." },

  // --- writing advice (what does the CV say?) -------------------------------------
  "length.too_long": { t: (p) => `${p.pages} pages`, a: "Les recruteurs survolent : deux pages au maximum, une seule en début de carrière. Gardez les expériences récentes et pertinentes." },
  "length.two_pages_junior": { t: (p) => `2 pages pour environ ${p.years} an(s) d’expérience`, a: "Une page est la norme en dessous d’une dizaine d’années d’expérience. Resserrez sur ce qui compte pour le poste visé." },
  "length.ok": { t: (p) => `Longueur adaptée (${p.pages} page${p.pages === "1" ? "" : "s"})` },
  "density.sparse": { t: (p) => `Environ ${p.words} mots par page : un CV peu fourni`, a: "Détaillez vos réalisations : contexte, actions, résultats." },
  "density.dense": { t: (p) => `Environ ${p.words} mots par page : une page très dense`, a: "Une page dense est survolée, pas lue. Gardez les points les plus forts et aérez." },
  "results.none": { t: () => "Aucun résultat chiffré", a: "Les recruteurs cherchent des résultats, pas seulement des tâches : combien, combien de fois, en combien de temps. « Réduit de 40 % le temps de déploiement » plutôt que « Gestion des déploiements »." },
  "results.few": { t: (p) => `Peu de résultats chiffrés (${p.count})`, a: "Ajoutez des chiffres là où c’est possible : volumes, pourcentages, délais, montants, tailles d’équipe." },
  "results.ok": { t: (p) => `${p.count} résultats chiffrés` },
  "verbs.few": { t: (p) => `Seulement ${p.ratio} % des lignes commencent par un verbe d’action`, a: "Commencez chaque réalisation par un verbe d’action (piloté, conçu, réduit, déployé, négocié) plutôt que par un nom ou une formule passive." },
  "verbs.ok": { t: (p) => `${p.ratio} % des lignes commencent par un verbe d’action` },
  "bullets.long": { t: (p) => `${p.count} ligne(s) de plus de 220 caractères`, a: "Une réalisation tient en une ou deux lignes. Coupez ou scindez les phrases trop longues." },
  "bullets.few": { t: () => "Peu de listes à puces", a: "Les recruteurs lisent en diagonale : présentez vos réalisations en courtes lignes à puces plutôt qu’en paragraphes." },
  "pronouns.many": { t: (p) => `${p.count} mots à la première personne`, a: "Le CV se lit sans « je » : écrivez « Conçu une API… » plutôt que « J’ai conçu une API… »." },
  "headline.missing": { t: () => "Pas de titre sous le nom", a: "Un intitulé de poste sous le nom (« Ingénieure DevOps ») dit tout de suite ce que vous cherchez, et c’est souvent le premier mot-clé filtré par un ATS." },
  "headline.ok": { t: (p) => `Titre : ${p.title}` },
  "summary.missing": { t: () => "Pas de court profil en tête de CV", a: "Deux ou trois lignes de profil en haut du CV (expérience, spécialité, ce que vous cherchez) aident le recruteur et donnent des mots-clés à l’ATS." },
  "links.linkedin": { t: () => "Profil LinkedIn indiqué" },
  "links.no_linkedin": { t: () => "Pas de profil LinkedIn", a: "Beaucoup de recruteurs vérifient le profil LinkedIn. Ajoutez l’adresse en clair (linkedin.com/in/…)." },
  "languages.no_level": { t: (p) => `Langue(s) sans niveau : ${p.languages}`, a: "Précisez le niveau : CECRL (B2, C1), TOEIC, « courant », « professionnel »." },
  "order.chronological": { t: () => "Les postes les plus anciens d’abord", a: "L’ordre antéchronologique (le plus récent en premier) est attendu : c’est le poste actuel que le recruteur lit en premier." },
  "personal.ssn": { t: () => "Un numéro de sécurité sociale apparaît dans le CV", a: "Ne le mettez jamais sur un CV : il n’est utile qu’à l’embauche et expose à l’usurpation d’identité." },
  "personal.data": { t: (p) => `Données personnelles : ${list(personalNames.fr, p.items)}`, a: "Âge, date de naissance, situation familiale et nationalité sont facultatifs en France et peuvent exposer à des biais. Ne les indiquez que si l’offre le justifie." },
  "photo.present": { t: (p) => `${p.count} image(s) dans le PDF`, a: "La photo est facultative en France et déconseillée pour les candidatures anglo-saxonnes ; les ATS l’ignorent. Si vous en mettez une, qu’elle soit professionnelle et sobre." },
  "cliches.found": { t: (p) => `Adjectifs génériques : ${p.words}`, a: "« Dynamique », « motivé », « rigoureux » n’apprennent rien au recruteur. Montrez-le par une réalisation plutôt que de l’affirmer." },
};

const en: Record<string, Entry> = {
  "text_layer.missing": { t: () => "Almost no text in the PDF", a: "The PDF is probably an image (scan, image export): an ATS reads nothing, or relies on approximate character recognition. Export the CV from your word processor as a text PDF." },
  "text_layer.ok": { t: (p) => `The PDF has a text layer (${p.chars} characters)` },
  "extractors.failed": { t: () => "An extractor could not read the file", a: "Some software will not open this PDF. Export it again with another tool or as PDF/A." },
  "extractors.ok": { t: (p) => `${p.count} extractors read the file` },
  "pages.many": { t: (p) => `${p.pages} pages`, a: "Beyond two pages, the CV is skimmed and some ATS cut the reading short." },
  "pages.ok": { t: (p) => `${p.pages} page${p.pages === "1" ? "" : "s"}` },
  "fonts.problem": { t: () => "Font problems", a: "Fonts that are not embedded or have no Unicode table make some characters unreadable. Embed the fonts when exporting (PDF/A) or change the font." },
  "fonts.ok": { t: (p) => `Fonts embedded, with a Unicode table (${p.count})` },
  "characters.unreadable": { t: () => "Unreadable characters (�)", a: "Characters with no known meaning: often an emoji or a symbol missing from the font. Replace them with text." },
  "characters.icons": { t: () => "Icons extracted as meaningless characters", a: "Icon fonts (Font Awesome…) have no standard character behind their glyphs, so each extractor improvises. Write the word (“Email:”) next to or instead of the icon." },
  "characters.ok": { t: () => "No icon or unknown character in the text" },
  "ligatures.found": { t: () => "Ligatures extracted as single characters", a: "“ﬁ” instead of “fi”: “certiﬁcation” no longer matches the keyword “certification”. Disable ligatures or change the font." },
  "ligatures.ok": { t: () => "No ligature characters" },
  "bullets.detached": { t: () => "Bullets detached from their text", a: "The bullet is read alone on its line. A line-by-line parser sees lines that mean nothing: use a plain dash." },
  "bullets.ok": { t: () => "Bullets stay with their text" },
  "contact.email_missing": { t: () => "No email address found", a: "No extractor finds an email: it may be in an image, a header, or broken by an icon. Write it in plain text, in the body of the document." },
  "contact.phone_missing": { t: () => "No phone number found", a: "Write the number in plain text, for example +44 20 7946 0958." },
  "contact.email_partial": { t: (p) => `The email is only found by some extractors (${p.extractors})`, a: "Depending on the software, it will be read or not. Avoid icons and headers around the address." },
  "contact.phone_partial": { t: (p) => `The phone number is only found by some extractors (${p.extractors})`, a: "Depending on the software, it will be read or not. Avoid icons and unusual spacing." },
  "contact.email_ok": { t: () => "The email address is found" },
  "contact.phone_ok": { t: () => "The phone number is found" },
  "sections.missing": { t: (p) => `Usual section titles not found: ${list(sectionNames.en, p.sections)}`, a: "ATS look for the usual words, alone on their line: Experience, Education, Skills. “My journey” is not one of them." },
  "sections.ok": { t: () => "Usual section titles found" },
  "sections.order": { t: () => "The extractors read the sections in different orders", a: "Columns or floating blocks: each piece of software rebuilds the page its own way. A single column avoids the problem." },
  "label_columns.apart": { t: () => "Labels read apart from their values", a: "A column of short items (labels, places, dates) is read as one block, then the values: nothing ties “Ansible, Git” to “Automation”. Write them on the same line: “Automation: Ansible, Git”." },
  "label_columns.ok": { t: () => "Labels stay next to their values" },
  "dates.none": { t: () => "No dates found", a: "An ATS builds your career from the dates of each position. Add them, as 01/2020 – 06/2024 or 2020 – 2024." },
  "dates.mixed": { t: () => "Several date formats", a: "Pick one format and use it everywhere: “2020 – 2024” or “01/2020 – 06/2024”." },
  "dates.ok": { t: (p) => `One date format${p.count ? ` (${p.count} dates)` : ""}` },
  "metadata.no_title": { t: () => "The PDF has no title", a: "Some ATS and every PDF viewer show it. Set it in the document properties: “First Last – CV”." },
  "metadata.ok": { t: () => "PDF properties filled in" },
  "profile.undated": { t: (p) => `${p.count} position(s) found without their dates`, a: "The parser finds the jobs but not the dates next to them: they are read elsewhere, often in a separate column. Put the dates on the line of the job title or the company." },
  "profile.completeness": { t: (p) => `Candidate profile: ${p.percent}% of the usual fields filled`, a: "The form an ATS fills in from your CV: name, contact details, dated jobs, education, skills. What it cannot place is not lost, but it is not in the fields recruiters filter on." },

  "length.too_long": { t: (p) => `${p.pages} pages`, a: "Recruiters skim: two pages at most, one early in a career. Keep the recent, relevant experience." },
  "length.two_pages_junior": { t: (p) => `2 pages for about ${p.years} year(s) of experience`, a: "One page is the norm below about ten years of experience. Focus on what matters for the job." },
  "length.ok": { t: (p) => `Suitable length (${p.pages} page${p.pages === "1" ? "" : "s"})` },
  "density.sparse": { t: (p) => `About ${p.words} words per page: a thin CV`, a: "Describe your achievements: context, actions, results." },
  "density.dense": { t: (p) => `About ${p.words} words per page: a very dense page`, a: "A dense page is skimmed, not read. Keep the strongest points and leave some space." },
  "results.none": { t: () => "No quantified results", a: "Recruiters look for results, not only tasks: how much, how many, how fast. “Cut deployment time by 40%” rather than “Managed deployments”." },
  "results.few": { t: (p) => `Few quantified results (${p.count})`, a: "Add numbers where you can: volumes, percentages, durations, amounts, team sizes." },
  "results.ok": { t: (p) => `${p.count} quantified results` },
  "verbs.few": { t: (p) => `Only ${p.ratio}% of the lines start with an action verb`, a: "Start each achievement with an action verb (led, designed, cut, shipped, negotiated) rather than a noun or a passive phrase." },
  "verbs.ok": { t: (p) => `${p.ratio}% of the lines start with an action verb` },
  "bullets.long": { t: (p) => `${p.count} line(s) over 220 characters`, a: "An achievement fits in one or two lines. Cut or split long sentences." },
  "bullets.few": { t: () => "Few bullet points", a: "Recruiters skim: present your achievements as short bullet points rather than paragraphs." },
  "pronouns.many": { t: (p) => `${p.count} first-person words`, a: "A CV reads without “I”: write “Designed an API…” rather than “I designed an API…”." },
  "headline.missing": { t: () => "No job title under the name", a: "A job title under your name (“DevOps Engineer”) says at once what you are looking for, and it is often the first keyword an ATS filters on." },
  "headline.ok": { t: (p) => `Title: ${p.title}` },
  "summary.missing": { t: () => "No short profile at the top", a: "Two or three lines of profile at the top (experience, speciality, what you are looking for) help the recruiter and give the ATS keywords." },
  "links.linkedin": { t: () => "LinkedIn profile included" },
  "links.no_linkedin": { t: () => "No LinkedIn profile", a: "Many recruiters check LinkedIn. Add the address in plain text (linkedin.com/in/…)." },
  "languages.no_level": { t: (p) => `Language(s) without a level: ${p.languages}`, a: "State the level: CEFR (B2, C1), TOEIC, “fluent”, “professional”." },
  "order.chronological": { t: () => "Oldest positions first", a: "Reverse chronological order (most recent first) is expected: the recruiter reads your current job first." },
  "personal.ssn": { t: () => "A social security number appears in the CV", a: "Never put it on a CV: it is only needed when you are hired, and it exposes you to identity theft." },
  "personal.data": { t: (p) => `Personal data: ${list(personalNames.en, p.items)}`, a: "Age, date of birth, family status and nationality are not needed and can expose you to bias. Only include them if the job requires it." },
  "photo.present": { t: (p) => `${p.count} image(s) in the PDF`, a: "Leave the photo out for UK and US applications; ATS ignore it anyway. If you include one, keep it professional." },
  "cliches.found": { t: (p) => `Generic adjectives: ${p.words}`, a: "“Dynamic”, “motivated”, “hard-working” tell the recruiter nothing. Show it with an achievement instead." },
};

export const dicts = { fr, en };

/** Title and advice of a finding in the reader's language; null for an unknown code. */
export function translateFinding(lang: Lang, code: string | undefined, params: P | undefined): { title: string; advice: string } | null {
  const e = code ? dicts[lang][code] : undefined;
  if (!e) return null;
  const p = params ?? {};
  return { title: e.t(p), advice: typeof e.a === "function" ? e.a(p) : (e.a ?? "") };
}
