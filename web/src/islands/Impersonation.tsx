// Banner shown on the private pages while an admin is logged in as another
// account, with the way back to the admin's own session.
import { useEffect, useState } from "react";
import { adminDict } from "../i18n/admin";
import { path, type Lang } from "../i18n/routes";
import { admin, api, type Me } from "../lib/api";
import { LinkButton, Message } from "./ui";

export default function Impersonation({ lang }: { lang: Lang }) {
  const b = adminDict[lang].banner;
  const [me, setMe] = useState<Me | null>(null);
  const [pending, setPending] = useState(false);
  useEffect(() => {
    api.me().then(setMe, () => setMe(null));
  }, []);
  if (!me?.impersonator || !me.user) return null;
  return (
    <div className="pt-4">
      <Message tone="warning" title={b.text(me.user.email, me.impersonator)} role="status">
        <LinkButton
          disabled={pending}
          onClick={async () => {
            setPending(true);
            try {
              await admin.stopImpersonating();
            } finally {
              location.href = path("admin", lang) + "#users";
            }
          }}
        >
          {b.stop}
        </LinkButton>
      </Message>
    </div>
  );
}
