// Sample audit: a fictional CV built to contain the classic mistakes, read
// step by step the way the analyzer and an ATS read it. The extracted text is
// a faithful reconstruction of what pdftotext returns for this kind of layout.
import type { Lang } from "./routes";
import type { Tone } from "../lib/tones";

export type FieldState = "ok" | "partial" | "missing";

export interface AuditDict {
  title: string;
  description: string;
  eyebrow: string;
  heading: string;
  lead: string;
  fictional: string;
  toc: string;
  steps: { cv: string; text: string; fields: string; problems: string; advice: string; fixed: string };
  cvLead: string;
  cvCaption: string;
  cv: {
    header: string;
    initials: string;
    photo: string;
    phone: string;
    email: string;
    city: string;
    personal: string;
    skillsTitle: string;
    skills: { name: string; level: number }[];
    langsTitle: string;
    langs: { name: string; stars: number }[];
    qualitiesTitle: string;
    qualities: string;
    name: string;
    role: string;
    profile: string;
    expTitle: string;
    jobs: { title: string; dates: string; bullets: string[] }[];
    eduTitle: string;
    edu: { title: string; dates: string }[];
  };
  marker: (n: number) => string;
  textLead: string;
  textCaption: string;
  extract: string[];
  /** Lines of `extract` to highlight, with the problem number they illustrate. */
  extractMarks: Record<number, number>;
  textNotes: string[];
  fieldsLead: string;
  fieldHead: { field: string; read: string; state: string };
  fieldStates: Record<FieldState, string>;
  fields: { field: string; read: string; state: FieldState; problem?: number }[];
  problemsLead: string;
  labels: { seen: string; why: string; fix: string; severity: Record<"error" | "warning" | "info", string> };
  problems: { tone: Extract<Tone, "error" | "warning" | "info">; title: string; seen: string; why: string; fix: string }[];
  adviceLead: string;
  advice: { title: string; before: string; after: string; text: string }[];
  beforeLabel: string;
  afterLabel: string;
  fixedLead: string;
  fixedCaption: string;
  fixedExtract: string[];
  fixedResultTitle: string;
  fixedResult: string;
  ctaTitle: string;
  cta: string;
}

const fr: AuditDict = {
  title: "Exemple d’audit pas à pas d’un CV · AuditMyCV",
  description:
    "Un CV fictif truffé d’erreurs classiques, lu comme un ATS le lit : texte extrait, fiche candidat remplie, chaque problème expliqué avec sa cause et sa correction.",
  eyebrow: "Exemple d’audit · CV fictif",
  heading: "Un CV soigné, une fiche candidat vide.",
  lead:
    "Ce CV a été conçu pour contenir les erreurs que l’on rencontre le plus souvent : deux colonnes, pictogrammes, barres de niveau, intitulés originaux. À l’œil, il est propre. Voici, étape par étape, ce qu’en retient un logiciel de recrutement.",
  fictional: "Camille Martin n’existe pas : le CV, l’entreprise et les coordonnées sont inventés.",
  toc: "Étapes de l’audit",
  steps: {
    cv: "1. Le CV tel que le recruteur le voit",
    text: "2. Le texte que la machine récupère",
    fields: "3. La fiche candidat remplie par l’ATS",
    problems: "4. Les problèmes, un par un",
    advice: "5. Les conseils de rédaction",
    fixed: "6. La version corrigée",
  },
  cvLead:
    "Mise en page en deux colonnes, colonne latérale colorée, photo, pictogrammes devant les coordonnées, barres et étoiles pour les niveaux, dates alignées à droite, en-tête « CV » répété. Les pastilles numérotées renvoient aux problèmes de l’étape 4.",
  cvCaption: "Le CV fictif de Camille Martin, tel qu’il s’affiche dans un lecteur PDF (reproduction).",
  cv: {
    header: "CV Camille Martin — 1/1",
    initials: "CM",
    photo: "Photo",
    phone: "06 12 34 56 78",
    email: "camille.martin@exemple.fr",
    city: "Lyon",
    personal: "Née le 12/03/1994 · Célibataire",
    skillsTitle: "Compétences",
    skills: [
      { name: "PHP", level: 4 },
      { name: "JavaScript", level: 3 },
      { name: "SQL", level: 4 },
      { name: "Docker", level: 2 },
    ],
    langsTitle: "Langues",
    langs: [
      { name: "Anglais", stars: 4 },
      { name: "Espagnol", stars: 2 },
    ],
    qualitiesTitle: "Qualités",
    qualities: "Dynamique · Motivée · Esprit d’équipe",
    name: "CAMILLE MARTIN",
    role: "Développement web full-stack",
    profile: "Développeuse passionnée et dynamique, à la recherche de nouveaux défis.",
    expTitle: "Mon parcours",
    jobs: [
      {
        title: "Développement web — Agence Pixel, Lyon",
        dates: "2022 – aujourd’hui",
        bullets: ["Participation au développement de sites clients", "Maintenance des applications"],
      },
      { title: "Stage développement — Nébula", dates: "2021", bullets: ["Aide à la mise en place d’une API"] },
    ],
    eduTitle: "Ce que j’ai appris",
    edu: [
      { title: "Licence pro développement web, Université Lyon 1", dates: "2021" },
      { title: "Certiﬁcation AWS Cloud Practitioner", dates: "2023" },
    ],
  },
  marker: (n) => `Problème ${n}`,
  textLead:
    "Un ATS ne « regarde » pas la page : il demande le texte au PDF, dans l’ordre où les objets ont été écrits dans le fichier, puis le découpe en lignes. Voici ce que renvoie pdftotext, l’extracteur le plus répandu. Les lignes surlignées sont celles qui posent problème.",
  textCaption: "Sortie de pdftotext pour ce CV (reconstitution fidèle). Les caractères invisibles sont rendus visibles entre crochets.",
  extract: [
    "CV Camille Martin — 1/1",
    "CM",
    "[U+F095] 06 12 34 56 78",
    "[U+F0E0] camille.martin@exemple.fr",
    "[U+F3C5] Lyon",
    "Née le 12/03/1994 · Célibataire",
    "COMPÉTENCES",
    "PHP",
    "JavaScript",
    "SQL",
    "Docker",
    "LANGUES",
    "Anglais",
    "Espagnol",
    "QUALITÉS",
    "Dynamique · Motivée · Esprit d’équipe",
    "CAMILLE MARTIN",
    "Développement web full-stack",
    "Développeuse passionnée et dynamique, à la recherche de nouveaux défis.",
    "MON PARCOURS",
    "Développement web — Agence Pixel, Lyon",
    "• Participation au développement de sites clients",
    "• Maintenance des applications",
    "Stage développement — Nébula",
    "• Aide à la mise en place d’une API",
    "CE QUE J’AI APPRIS",
    "Licence pro développement web, Université Lyon 1",
    "Certi[ﬁ]cation AWS Cloud Practitioner",
    "2022 – aujourd’hui",
    "2021",
    "2021",
    "2023",
  ],
  extractMarks: { 0: 3, 2: 5, 3: 5, 4: 5, 7: 6, 8: 6, 9: 6, 10: 6, 12: 6, 13: 6, 16: 3, 19: 1, 25: 1, 27: 7, 28: 2, 29: 2, 30: 2, 31: 2 },
  textNotes: [
    "La colonne de gauche est lue en entier avant la colonne principale : le nom arrive en 17e ligne, après les langues.",
    "Les pictogrammes sont des caractères d’une police d’icônes : dans le texte, ce sont des codes sans signification.",
    "Les barres et les étoiles sont des dessins : il ne reste que « PHP », « Anglais »… sans niveau.",
    "Les dates, alignées dans leur propre colonne, sont regroupées à la fin, détachées des postes.",
    "« ﬁ » est une ligature : un seul caractère (U+FB01) au lieu de « f » + « i ».",
  ],
  fieldsLead:
    "À partir de ce texte, l’ATS remplit la fiche que le recruteur consulte et dans laquelle il cherche. Il le fait avec des règles simples : la première ligne est le nom, une ligne qui ressemble à « Expérience » ouvre la rubrique expérience, une date sur la ligne d’un poste en donne la période. Quand ces règles échouent, la case reste vide, sans prévenir.",
  fieldHead: { field: "Champ de la fiche", read: "Ce que l’ATS a compris", state: "État" },
  fieldStates: { ok: "Rempli", partial: "Incomplet", missing: "Vide ou faux" },
  fields: [
    { field: "Nom", read: "CV Camille Martin — 1/1", state: "missing", problem: 3 },
    { field: "E-mail", read: "camille.martin@exemple.fr", state: "ok" },
    { field: "Téléphone", read: "06 12 34 56 78", state: "ok" },
    { field: "Ville", read: "Lyon", state: "partial", problem: 5 },
    { field: "Titre", read: "Développement web full-stack", state: "ok" },
    { field: "Expériences", read: "Aucune : la rubrique « Mon parcours » n’est pas reconnue", state: "missing", problem: 1 },
    { field: "Périodes d’emploi", read: "Aucune : les dates ne sont rattachées à aucun poste", state: "missing", problem: 2 },
    { field: "Formation", read: "Aucune : la rubrique « Ce que j’ai appris » n’est pas reconnue", state: "missing", problem: 1 },
    { field: "Compétences", read: "PHP, JavaScript, SQL, Docker (sans niveau)", state: "partial", problem: 6 },
    { field: "Langues", read: "Anglais, Espagnol (sans niveau)", state: "partial", problem: 6 },
    { field: "Certification « AWS »", read: "Introuvable par la recherche « certification »", state: "missing", problem: 7 },
  ],
  problemsLead:
    "Chaque problème est classé comme dans un vrai rapport : bloquant (une information est perdue), à vérifier (elle est déformée ou dépend de l’outil), conseil (le texte passe, mais il sert mal la candidature).",
  labels: {
    seen: "Ce qu’on observe",
    why: "Pourquoi",
    fix: "Correction",
    severity: { error: "Bloquant", warning: "À vérifier", info: "Conseil" },
  },
  problems: [
    {
      tone: "error",
      title: "Intitulés de rubrique non reconnus",
      seen: "« Mon parcours » et « Ce que j’ai appris » ne déclenchent aucune rubrique : expériences et formation restent vides.",
      why: "Les ATS découpent le CV avec une liste d’intitulés connus (Expérience, Expérience professionnelle, Formation, Compétences, Langues…). Un intitulé créatif n’est pas dans la liste : tout ce qui suit est rangé dans un bloc « divers » que personne ne lit.",
      fix: "Utilisez les intitulés attendus : « Expérience professionnelle », « Formation », « Compétences », « Langues », « Certifications ».",
    },
    {
      tone: "error",
      title: "Dates dans une colonne séparée",
      seen: "Les quatre dates arrivent à la fin du texte, après la formation. Aucun poste n’a de période, et l’ATS ne peut pas calculer l’expérience.",
      why: "Une date alignée à droite dans une cellule ou un cadre est un objet distinct. L’extracteur la lit avec sa colonne, pas avec la ligne du poste. Les ATS cherchent la période sur la ligne de l’intitulé ou juste en dessous.",
      fix: "Écrivez la date sur la ligne du poste, dans le même bloc de texte : « Développeuse web — Agence Pixel, Lyon · 2022 – aujourd’hui ».",
    },
    {
      tone: "warning",
      title: "En-tête lu comme le nom",
      seen: "La première ligne du texte est « CV Camille Martin — 1/1 » : c’est elle qui devient le nom du candidat. Le vrai nom n’arrive qu’en 17e ligne, après la colonne latérale.",
      why: "Beaucoup d’ATS prennent la première ligne non vide pour le nom. Les en-têtes et pieds de page sont écrits en premier dans le fichier, et la colonne latérale passe avant la colonne principale.",
      fix: "Supprimez l’en-tête « CV » et la pagination, et placez le nom en haut de la colonne principale, en premier dans le flux du document.",
    },
    {
      tone: "warning",
      title: "Mise en page en deux colonnes",
      seen: "Compétences, langues et qualités sont lues avant le nom et le titre ; selon l’extracteur, les deux colonnes peuvent même s’entremêler ligne à ligne.",
      why: "Un PDF ne connaît pas les colonnes : il contient des morceaux de texte positionnés. Chaque extracteur reconstitue l’ordre à sa façon ; pdftotext, pdfminer et Tika ne donnent pas le même résultat (voir les onglets d’un vrai rapport).",
      fix: "Une seule colonne pour le contenu. Si vous tenez à une colonne latérale, n’y mettez que des éléments secondaires et vérifiez l’ordre dans le rapport.",
    },
    {
      tone: "warning",
      title: "Pictogrammes à la place des libellés",
      seen: "Les icônes de téléphone, d’e-mail et de lieu deviennent des codes [U+F095], [U+F0E0], [U+F3C5]. La ville n’est précédée d’aucun mot qui dise que c’en est une.",
      why: "Les icônes viennent d’une police spéciale (Font Awesome…) : dans le texte, ce sont des caractères privés sans signification. Le téléphone et l’e-mail se reconnaissent à leur forme ; une ville seule, non.",
      fix: "Écrivez les libellés en toutes lettres (« Téléphone : », « Ville : Lyon ») ou gardez l’icône mais ajoutez le mot.",
    },
    {
      tone: "warning",
      title: "Niveaux dessinés (barres, étoiles)",
      seen: "Il reste « PHP », « Anglais »… sans aucun niveau. Les quatre barres et les étoiles ont disparu.",
      why: "Une barre de progression est un rectangle coloré, pas du texte. Et même lue, « 4 étoiles sur 5 » ne veut rien dire pour un recruteur : 4 sur 5 par rapport à quoi ?",
      fix: "Écrivez le niveau : « Anglais : C1 (TOEIC 945) », « PHP 8 / Symfony : 4 ans ». Pour les compétences, préférez la preuve dans les expériences.",
    },
    {
      tone: "warning",
      title: "Ligature dans « Certiﬁcation »",
      seen: "Le texte contient « Certiﬁcation » avec un seul caractère « ﬁ ». Une recherche « certification » ne le trouve pas.",
      why: "Certaines polices (et LaTeX par défaut) fusionnent « f » + « i » en un glyphe unique. Si le PDF ne dit pas comment le décomposer, l’extracteur rend le glyphe tel quel ; la recherche par mot-clé de l’ATS ne fait pas le rapprochement.",
      fix: "Désactivez les ligatures à l’export, ou utilisez une police qui les décompose correctement. Sous LaTeX : \\usepackage[T1]{fontenc} et \\input{glyphtounicode} avec \\pdfgentounicode=1.",
    },
    {
      tone: "info",
      title: "Données personnelles inutiles",
      seen: "Date de naissance, situation familiale et photo figurent sur le CV.",
      why: "Elles n’aident ni l’ATS ni le recruteur, exposent à des biais (âge, situation) et ne sont pas demandées dans de nombreux pays. La photo n’est de toute façon pas lue par la machine.",
      fix: "Retirez date de naissance, situation familiale et photo, sauf usage explicite du pays ou de l’offre.",
    },
  ],
  adviceLead:
    "Une fois le texte bien lu, reste à le rendre convaincant. Le rapport ajoute des conseils issus de ce que les recruteurs disent regarder en premier : des résultats chiffrés, des verbes d’action, le vocabulaire de l’offre.",
  beforeLabel: "Avant",
  afterLabel: "Après",
  advice: [
    {
      title: "Des résultats plutôt que des tâches",
      before: "Participation au développement de sites clients",
      after: "Développé 12 sites e-commerce (Symfony, Vue), dont 3 à plus de 50 000 visites par mois",
      text: "« Participation à » ne dit ni ce que vous avez fait, ni avec quoi, ni pour quel résultat. Un verbe d’action, une technologie, un chiffre.",
    },
    {
      title: "Un profil précis plutôt que des qualités",
      before: "Développeuse passionnée et dynamique, à la recherche de nouveaux défis.",
      after: "Développeuse PHP/Symfony, 4 ans d’expérience en e-commerce, à l’aise sur l’API et la mise en production.",
      text: "« Dynamique », « motivée », « esprit d’équipe » se retrouvent sur la majorité des CV et ne sont pas recherchés. Le profil doit contenir les mots-clés du poste.",
    },
    {
      title: "Les mots de l’offre",
      before: "Docker",
      after: "Docker, CI/CD (GitLab CI), PostgreSQL",
      text: "Les recruteurs filtrent la fiche par mots-clés tirés de l’offre. Collez l’annonce dans le rapport : il liste les termes présents dans l’offre et absents du CV.",
    },
  ],
  fixedLead:
    "Même contenu, une colonne, intitulés standards, dates sur la ligne du poste, libellés écrits, niveaux en texte. Le texte extrait se lit désormais dans l’ordre, et chaque champ de la fiche est rempli.",
  fixedCaption: "Sortie de pdftotext pour la version corrigée.",
  fixedExtract: [
    "Camille Martin",
    "Développeuse web PHP/Symfony",
    "Lyon · Téléphone : 06 12 34 56 78 · E-mail : camille.martin@exemple.fr",
    "Développeuse PHP/Symfony, 4 ans d’expérience en e-commerce, à l’aise sur l’API et la mise en production.",
    "EXPÉRIENCE PROFESSIONNELLE",
    "Développeuse web — Agence Pixel, Lyon · 2022 – aujourd’hui",
    "• Développé 12 sites e-commerce (Symfony, Vue), dont 3 à plus de 50 000 visites par mois",
    "• Réduit de 40 % le temps de chargement des pages produit (cache HTTP, requêtes SQL)",
    "Stagiaire développement — Nébula · 2021",
    "• Conçu l’API REST de facturation (PHP, PostgreSQL), utilisée par 300 clients",
    "FORMATION",
    "Licence professionnelle développement web — Université Lyon 1 · 2021",
    "CERTIFICATIONS",
    "AWS Certified Cloud Practitioner · 2023",
    "COMPÉTENCES",
    "PHP 8, Symfony, JavaScript, Vue.js, SQL, PostgreSQL, Docker, GitLab CI",
    "LANGUES",
    "Anglais : C1 (TOEIC 945) · Espagnol : B1",
  ],
  fixedResultTitle: "Résultat",
  fixedResult: "Fiche candidat : 11 champs sur 11 remplis, 2 expériences datées (4 ans au total), certifications trouvées par la recherche.",
  ctaTitle: "Et votre CV ?",
  cta: "L’analyse est gratuite et ne demande pas de compte. Vous verrez votre propre texte extrait, extracteur par extracteur, et la fiche que remplirait un ATS.",
};

const en: AuditDict = {
  title: "Step-by-step sample CV audit · AuditMyCV",
  description:
    "A fictional CV full of classic mistakes, read the way an ATS reads it: extracted text, candidate profile, each problem explained with its cause and its fix.",
  eyebrow: "Sample audit · Fictional CV",
  heading: "A polished CV, an empty candidate profile.",
  lead:
    "This CV was designed to contain the most common mistakes: two columns, icons, level bars, creative headings. To the eye, it looks clean. Here is, step by step, what recruitment software keeps of it.",
  fictional: "Camille Martin does not exist: the CV, the company and the contact details are made up.",
  toc: "Audit steps",
  steps: {
    cv: "1. The CV as the recruiter sees it",
    text: "2. The text the machine gets",
    fields: "3. The candidate profile filled in by the ATS",
    problems: "4. The problems, one by one",
    advice: "5. Writing advice",
    fixed: "6. The corrected version",
  },
  cvLead:
    "Two-column layout, coloured sidebar, photo, icons before the contact details, bars and stars for levels, right-aligned dates, a repeated “CV” header. The numbered badges point to the problems in step 4.",
  cvCaption: "Camille Martin’s fictional CV, as displayed in a PDF viewer (reproduction).",
  cv: {
    header: "CV Camille Martin — 1/1",
    initials: "CM",
    photo: "Photo",
    phone: "+44 7700 900123",
    email: "camille.martin@example.com",
    city: "Manchester",
    personal: "Born 12/03/1994 · Single",
    skillsTitle: "Skills",
    skills: [
      { name: "PHP", level: 4 },
      { name: "JavaScript", level: 3 },
      { name: "SQL", level: 4 },
      { name: "Docker", level: 2 },
    ],
    langsTitle: "Languages",
    langs: [
      { name: "French", stars: 4 },
      { name: "Spanish", stars: 2 },
    ],
    qualitiesTitle: "Qualities",
    qualities: "Dynamic · Motivated · Team player",
    name: "CAMILLE MARTIN",
    role: "Full-stack web development",
    profile: "Passionate and dynamic developer looking for new challenges.",
    expTitle: "My journey",
    jobs: [
      {
        title: "Web development — Pixel Agency, Manchester",
        dates: "2022 – present",
        bullets: ["Participated in the development of client websites", "Application maintenance"],
      },
      { title: "Development internship — Nebula", dates: "2021", bullets: ["Helped set up an API"] },
    ],
    eduTitle: "What I learned",
    edu: [
      { title: "BSc Web Development, University of Manchester", dates: "2021" },
      { title: "AWS Cloud Practitioner Certiﬁcation", dates: "2023" },
    ],
  },
  marker: (n) => `Problem ${n}`,
  textLead:
    "An ATS does not “look” at the page: it asks the PDF for its text, in the order the objects were written into the file, then splits it into lines. Here is what pdftotext, the most widespread extractor, returns. Highlighted lines are the problematic ones.",
  textCaption: "pdftotext output for this CV (faithful reconstruction). Invisible characters are shown in brackets.",
  extract: [
    "CV Camille Martin — 1/1",
    "CM",
    "[U+F095] +44 7700 900123",
    "[U+F0E0] camille.martin@example.com",
    "[U+F3C5] Manchester",
    "Born 12/03/1994 · Single",
    "SKILLS",
    "PHP",
    "JavaScript",
    "SQL",
    "Docker",
    "LANGUAGES",
    "French",
    "Spanish",
    "QUALITIES",
    "Dynamic · Motivated · Team player",
    "CAMILLE MARTIN",
    "Full-stack web development",
    "Passionate and dynamic developer looking for new challenges.",
    "MY JOURNEY",
    "Web development — Pixel Agency, Manchester",
    "• Participated in the development of client websites",
    "• Application maintenance",
    "Development internship — Nebula",
    "• Helped set up an API",
    "WHAT I LEARNED",
    "BSc Web Development, University of Manchester",
    "AWS Cloud Practitioner Certi[ﬁ]cation",
    "2022 – present",
    "2021",
    "2021",
    "2023",
  ],
  extractMarks: { 0: 3, 2: 5, 3: 5, 4: 5, 7: 6, 8: 6, 9: 6, 10: 6, 12: 6, 13: 6, 16: 3, 19: 1, 25: 1, 27: 7, 28: 2, 29: 2, 30: 2, 31: 2 },
  textNotes: [
    "The left column is read in full before the main column: the name arrives on line 17, after the languages.",
    "The icons are characters from an icon font: in the text, they are meaningless codes.",
    "Bars and stars are drawings: only “PHP”, “French”… remain, with no level.",
    "The dates, aligned in their own column, are grouped at the end, detached from the jobs.",
    "“ﬁ” is a ligature: a single character (U+FB01) instead of “f” + “i”.",
  ],
  fieldsLead:
    "From this text, the ATS fills in the profile the recruiter reads and searches. It does so with simple rules: the first line is the name, a line that looks like “Experience” opens the experience section, a date on a job’s line gives its period. When these rules fail, the field stays empty, silently.",
  fieldHead: { field: "Profile field", read: "What the ATS understood", state: "State" },
  fieldStates: { ok: "Filled", partial: "Incomplete", missing: "Empty or wrong" },
  fields: [
    { field: "Name", read: "CV Camille Martin — 1/1", state: "missing", problem: 3 },
    { field: "Email", read: "camille.martin@example.com", state: "ok" },
    { field: "Phone", read: "+44 7700 900123", state: "ok" },
    { field: "City", read: "Manchester", state: "partial", problem: 5 },
    { field: "Title", read: "Full-stack web development", state: "ok" },
    { field: "Experience", read: "None: the “My journey” section is not recognised", state: "missing", problem: 1 },
    { field: "Employment periods", read: "None: the dates are attached to no job", state: "missing", problem: 2 },
    { field: "Education", read: "None: the “What I learned” section is not recognised", state: "missing", problem: 1 },
    { field: "Skills", read: "PHP, JavaScript, SQL, Docker (no level)", state: "partial", problem: 6 },
    { field: "Languages", read: "French, Spanish (no level)", state: "partial", problem: 6 },
    { field: "“AWS” certification", read: "Not found by a “certification” search", state: "missing", problem: 7 },
  ],
  problemsLead:
    "Each problem is ranked as in a real report: blocking (information is lost), to check (it is distorted or depends on the tool), advice (the text gets through, but serves the application poorly).",
  labels: {
    seen: "What we see",
    why: "Why",
    fix: "Fix",
    severity: { error: "Blocking", warning: "To check", info: "Advice" },
  },
  problems: [
    {
      tone: "error",
      title: "Section headings not recognised",
      seen: "“My journey” and “What I learned” trigger no section: experience and education stay empty.",
      why: "ATSs split a CV using a list of known headings (Experience, Work experience, Education, Skills, Languages…). A creative heading is not on the list: everything after it ends up in a “misc” block nobody reads.",
      fix: "Use the expected headings: “Work experience”, “Education”, “Skills”, “Languages”, “Certifications”.",
    },
    {
      tone: "error",
      title: "Dates in a separate column",
      seen: "The four dates arrive at the end of the text, after education. No job has a period, and the ATS cannot compute years of experience.",
      why: "A date right-aligned in a cell or frame is a separate object. The extractor reads it with its column, not with the job’s line. ATSs look for the period on the job title’s line or just below.",
      fix: "Write the date on the job’s line, in the same text block: “Web developer — Pixel Agency, Manchester · 2022 – present”.",
    },
    {
      tone: "warning",
      title: "Header read as the name",
      seen: "The first line of text is “CV Camille Martin — 1/1”: it becomes the candidate’s name. The real name only arrives on line 17, after the sidebar.",
      why: "Many ATSs take the first non-empty line as the name. Headers and footers are written first in the file, and the sidebar comes before the main column.",
      fix: "Remove the “CV” header and page numbering, and put the name at the top of the main column, first in the document flow.",
    },
    {
      tone: "warning",
      title: "Two-column layout",
      seen: "Skills, languages and qualities are read before the name and title; depending on the extractor, the two columns may even interleave line by line.",
      why: "A PDF has no notion of columns: it holds positioned pieces of text. Each extractor rebuilds the order its own way; pdftotext, pdfminer and Tika do not agree (see the tabs of a real report).",
      fix: "One column for the content. If you want a sidebar, keep only secondary items in it and check the order in the report.",
    },
    {
      tone: "warning",
      title: "Icons instead of labels",
      seen: "The phone, email and location icons become codes [U+F095], [U+F0E0], [U+F3C5]. The city is preceded by no word saying it is one.",
      why: "Icons come from a special font (Font Awesome…): in the text, they are private characters with no meaning. Phone and email are recognised by their shape; a lone city is not.",
      fix: "Write labels in full (“Phone:”, “City: Manchester”), or keep the icon but add the word.",
    },
    {
      tone: "warning",
      title: "Drawn levels (bars, stars)",
      seen: "Only “PHP”, “French”… remain, with no level at all. The four bars and the stars are gone.",
      why: "A progress bar is a coloured rectangle, not text. And even if read, “4 stars out of 5” means nothing to a recruiter: 4 out of 5 compared to what?",
      fix: "Write the level: “French: C1 (DALF)”, “PHP 8 / Symfony: 4 years”. For skills, prefer evidence in your experience.",
    },
    {
      tone: "warning",
      title: "Ligature in “Certiﬁcation”",
      seen: "The text contains “Certiﬁcation” with a single “ﬁ” character. A “certification” search does not find it.",
      why: "Some fonts (and LaTeX by default) merge “f” + “i” into a single glyph. If the PDF does not say how to split it, the extractor returns the glyph as is; the ATS keyword search does not match it.",
      fix: "Disable ligatures on export, or use a font that maps them correctly. In LaTeX: \\usepackage[T1]{fontenc} and \\input{glyphtounicode} with \\pdfgentounicode=1.",
    },
    {
      tone: "info",
      title: "Unnecessary personal data",
      seen: "Date of birth, marital status and a photo appear on the CV.",
      why: "They help neither the ATS nor the recruiter, invite bias (age, situation) and are not expected in many countries (UK, US…). The photo is not read by the machine anyway.",
      fix: "Remove date of birth, marital status and photo, unless the country or the job ad explicitly asks for them.",
    },
  ],
  adviceLead:
    "Once the text is read correctly, it still has to convince. The report adds advice based on what recruiters say they look at first: quantified results, action verbs, the job ad’s vocabulary.",
  beforeLabel: "Before",
  afterLabel: "After",
  advice: [
    {
      title: "Results rather than tasks",
      before: "Participated in the development of client websites",
      after: "Built 12 e-commerce sites (Symfony, Vue), 3 of them above 50,000 monthly visits",
      text: "“Participated in” says neither what you did, nor with what, nor to what effect. One action verb, one technology, one number.",
    },
    {
      title: "A precise profile rather than qualities",
      before: "Passionate and dynamic developer looking for new challenges.",
      after: "PHP/Symfony developer, 4 years in e-commerce, comfortable with APIs and production releases.",
      text: "“Dynamic”, “motivated”, “team player” appear on most CVs and nobody searches for them. The profile should carry the job’s keywords.",
    },
    {
      title: "The job ad’s words",
      before: "Docker",
      after: "Docker, CI/CD (GitLab CI), PostgreSQL",
      text: "Recruiters filter profiles by keywords taken from the job ad. Paste the ad into the report: it lists the terms in the ad that are missing from the CV.",
    },
  ],
  fixedLead:
    "Same content, one column, standard headings, dates on the job’s line, written labels, levels as text. The extracted text now reads in order, and every profile field is filled.",
  fixedCaption: "pdftotext output for the corrected version.",
  fixedExtract: [
    "Camille Martin",
    "PHP/Symfony web developer",
    "Manchester · Phone: +44 7700 900123 · Email: camille.martin@example.com",
    "PHP/Symfony developer, 4 years in e-commerce, comfortable with APIs and production releases.",
    "WORK EXPERIENCE",
    "Web developer — Pixel Agency, Manchester · 2022 – present",
    "• Built 12 e-commerce sites (Symfony, Vue), 3 of them above 50,000 monthly visits",
    "• Cut product page load time by 40% (HTTP caching, SQL queries)",
    "Development intern — Nebula · 2021",
    "• Designed the billing REST API (PHP, PostgreSQL), used by 300 customers",
    "EDUCATION",
    "BSc Web Development — University of Manchester · 2021",
    "CERTIFICATIONS",
    "AWS Certified Cloud Practitioner · 2023",
    "SKILLS",
    "PHP 8, Symfony, JavaScript, Vue.js, SQL, PostgreSQL, Docker, GitLab CI",
    "LANGUAGES",
    "French: C1 (DALF) · Spanish: B1",
  ],
  fixedResultTitle: "Result",
  fixedResult: "Candidate profile: 11 of 11 fields filled, 2 dated jobs (4 years in total), certifications found by search.",
  ctaTitle: "What about your CV?",
  cta: "The analysis is free and needs no account. You will see your own extracted text, extractor by extractor, and the profile an ATS would fill in.",
};

export const audit: Record<Lang, AuditDict> = { fr, en };
