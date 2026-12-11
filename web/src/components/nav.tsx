"use client";

import { useEffect, useState } from "react";
import { Logo } from "./mascot";
import { docs, repo } from "./site";
import { ButtonLink, Icon } from "./ui";

export function SiteNav() {
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => {
    const update = () => setScrolled(window.scrollY > 8);
    update();
    window.addEventListener("scroll", update, { passive: true });
    return () => window.removeEventListener("scroll", update);
  }, []);

  return (
    <header className="site-header" data-scrolled={scrolled}>
      <div className="wrap">
        <nav className="site-nav" aria-label="Main">
          <Logo />
          <div className="links">
            <a href="/#how-it-works">Features</a>
            <a href="/#pricing">Pricing</a>
            <a href={docs}>Docs</a>
          </div>
          <div className="end">
            <a className="github" href={repo}>
              <Icon name="github" />
            </a>
            <ButtonLink tone="secondary" size="sm" href="/#pricing">
              Get the feed
            </ButtonLink>
          </div>
        </nav>
      </div>
    </header>
  );
}
