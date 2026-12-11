import type { Metadata } from "next";
import type { ReactNode } from "react";
import { SiteNav } from "@/components/nav";
import { SiteFooter } from "@/components/site";
import "./site.css";

export const metadata: Metadata = {
  metadataBase: new URL("https://tadpole.work"),
  title: { default: "tadpole: an open-source job crawler for your AI agent", template: "%s · tadpole" },
  description:
    "Crawl employers' own job boards on your machine, search them from Claude over MCP, and apply with your approval.",
  openGraph: {
    type: "website",
    siteName: "tadpole",
    url: "https://tadpole.work",
    title: "tadpole: an open-source job crawler for your AI agent",
    description:
      "Crawl employers' own job boards on your machine, search them from Claude over MCP, and apply with your approval.",
    images: [
      { url: "/og.png", width: 1200, height: 630, alt: "tadpole — the job crawler your agent can drive" },
    ],
  },
  twitter: {
    card: "summary_large_image",
    title: "tadpole: an open-source job crawler for your AI agent",
    description:
      "Crawl employers' own job boards on your machine, search them from Claude over MCP, and apply with your approval.",
    images: ["/og.png"],
  },
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en-GB">
      <head>
        <link rel="preload" href="/fonts/allo.woff2" as="font" type="font/woff2" crossOrigin="" />
      </head>
      <body>
        <div className="page">
          <SiteNav />
          <main>{children}</main>
          <SiteFooter />
        </div>
      </body>
    </html>
  );
}
