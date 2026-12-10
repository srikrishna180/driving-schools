import type { Route } from "./+types/privacy";
import { api } from "~/lib/api.server";
import type { Site } from "~/lib/types";
import { Shell } from "~/components/shell";
import { Prose } from "~/components/legal";

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [{ title: `${n} | Privacy policy` }];
}

export async function loader({ request }: Route.LoaderArgs) {
  return { site: await api<Site>(request, "/api/v1/site") };
}

export default function Privacy({ loaderData }: Route.ComponentProps) {
  const { site } = loaderData;
  return (
    <Shell site={site}>
      <Prose kicker="Legal" title="Privacy policy">
        <p>
          This Privacy Policy explains how Drive Academy collects, uses and protects your personal
          information when you use our website or communicate with us.
        </p>

        <h2>What is collected</h2>
        <ul>
          <li>
            Drive Academy collects your personal information when you use the website and
            communicate by email or phone. This information can include your name, contact
            information, phone numbers and payment information.
          </li>
          <li>
            We may also collect non-personal information such as your IP address, browser version
            and operating system, which may be released in anonymous form.
          </li>
          <li>
            Any credit card details are processed securely in a PCI compliant payment gateway using
            a secure HTTPS internet connection.
          </li>
          <li>
            Like most websites, Drive Academy uses cookies to store a user's website preferences.
          </li>
        </ul>

        <h2>How your information is used</h2>
        <ul>
          <li>
            The personal information collected is used for billing, identification, authentication,
            service improvement, research and website development.
          </li>
          <li>
            Drive Academy will not share your personal information with anyone except to provide the
            requested services, develop our products, protect our rights, assist with a lawful
            investigation, comply with the law, or to contact you.
          </li>
        </ul>

        <h2>Business transfers</h2>
        <p>
          If Drive Academy is acquired, or in the unlikely event that it goes out of business, user
          information would be one of the assets transferred or acquired by a third party.
        </p>

        <h2>Questions or complaints</h2>
        <p>
          Your privacy is taken seriously. You can contact Drive Academy anytime at{" "}
          <a href={`mailto:${site.email}`}>{site.email}</a> with any questions or complaints
          regarding how your personal information is handled.
        </p>
      </Prose>
    </Shell>
  );
}
