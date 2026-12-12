import { Fragment } from "react";
import { CommandBlock } from "@/components/copy";
import { Demo } from "@/components/demo";
import { DitherGlow, LogoTile, StepCard, TrustItem } from "@/components/marketing";
import { Mascot } from "@/components/mascot";
import { Pricing } from "@/components/pricing";
import { ApprovalCard, type Field, ToolCallRow, UserBubble } from "@/components/product";
import { installCommand } from "@/components/site";
import { Button, ButtonLink, StatusChip } from "@/components/ui";

const sources = [
  { name: "Greenhouse", logo: "/logos/greenhouse.svg" },
  { name: "Lever", logo: "/logos/lever.png" },
  { name: "Ashby", logo: "/logos/ashby.png" },
  { name: "Workday", logo: "/logos/workday.png" },
];

const agents: { name: string; logo?: string; mark?: string }[] = [
  { name: "Claude Code", logo: "/logos/claude.svg" },
  { name: "Claude Desktop", logo: "/logos/claude.svg" },
  { name: "Cursor", mark: "cursor" },
  { name: "Codex", mark: "openai" },
];

const controlFields: Field[] = [
  { kind: "filled", label: "Years working on distributed systems", source: "From your CV", answer: "5" },
  {
    kind: "filled",
    label: "Are you authorised to work in the UK?",
    source: "From your profile",
    answer: "Yes",
  },
  { kind: "filled", label: "Salary expectations", source: "You set this", answer: "£95,000 base" },
  {
    kind: "filled",
    label: "What's a system you're proud of, and why?",
    source: "Drafted from your CV",
    answer:
      "A bidding service at my last job that cut p99 latency from 180 ms to 40 ms by moving hot paths off a shared Postgres.",
  },
  { kind: "legal", label: "Arbitration agreement" },
  { kind: "legal", label: "Equal opportunities survey (optional)" },
];

const trustRules = [
  {
    icon: "hand",
    title: "Nothing is sent without your yes.",
    text: "Applications wait in your dashboard with each answer shown.",
  },
  {
    icon: "signature",
    title: "Legal questions are yours.",
    text: "The agent never fills arbitration, consent or certification.",
  },
  {
    icon: "monitor",
    title: "Sent in a browser you can watch.",
    text: "A visible Chrome window on your machine. If a CAPTCHA appears, tadpole waits for you.",
  },
  {
    icon: "gauge",
    title: "10 a day, no duplicates.",
    text: "Raise the cap to 50. One application per role every 30 days.",
  },
  {
    icon: "circle-help",
    title: "No silent retries.",
    text: "An interrupted submission stays unknown until you confirm what happened.",
  },
  {
    icon: "lock",
    title: "Your CV stays on your machine.",
    text: "Semantic search sends only your search text.",
  },
];

const tools = [
  { name: "search_jobs", text: "Location, country, seniority, type, salary and date filters." },
  { name: "get_job", text: "The posting as the employer wrote it." },
  { name: "prepare_application", text: "Fills the form from your profile and waits for your approval." },
  { name: "list_applications", text: "Where you applied and what happened, with screenshots." },
  { name: "mark_status", text: "Set interview, rejected or offer." },
];

const faq = [
  {
    q: "What does lifetime mean?",
    a: "Feed access and updates for as long as tadpole runs, under fair use. If the hosted feed ever shuts down, the seed list and job history are published so you can host it yourself.",
  },
  {
    q: "Is the crawler really free?",
    a: "Yes. The binary is AGPL-3.0 and does everything locally. Paying only unlocks the hosted feed.",
  },
  { q: "Where does my CV go?", a: "Nowhere. It stays on your machine, and your own AI agent reads it." },
  {
    q: "Does it solve CAPTCHAs?",
    a: "No. Applications are submitted in a visible browser on your machine, and you solve any challenge yourself.",
  },
  {
    q: "Which job boards?",
    a: "Greenhouse, Lever, Ashby and Workday, read from employers' own public APIs.",
  },
];

function Hero() {
  return (
    <section className="hero">
      <div className="hero-glow wide-only">
        <DitherGlow anchor="edges" />
      </div>
      <div className="hero-glow narrow-only">
        <DitherGlow anchor="phone" />
      </div>
      <span className="hero-rule hero-rule-left" aria-hidden="true" />
      <span className="hero-rule hero-rule-right" aria-hidden="true" />
      <div className="wrap hero-copy">
        <p className="kicker">
          Open source
          <span className="kicker-sep" />
          <span className="kicker-tag">AGPL-3.0</span>
        </p>
        <h1>
          The job crawler <span className="hl">your&nbsp;agent</span> can drive.
        </h1>
        <p className="subcopy">
          tadpole crawls{" "}
          <span className="inline-sources">
            {sources.map((source) => (
              <img key={source.name} src={source.logo} alt={source.name} width={22} height={22} />
            ))}
          </span>{" "}
          straight from employers&rsquo; own boards into a database on your machine. Your agent searches it,
          fills the forms, and waits for your yes.
        </p>
        <div className="hero-cta">
          <div className="hero-command">
            <CommandBlock command={installCommand} />
          </div>
          <ButtonLink tone="solid" size="lg" href="/#pricing">
            Get the feed
          </ButtonLink>
        </div>
      </div>
      <div className="wrap hero-product">
        <Demo />
      </div>
    </section>
  );
}

function Manifesto() {
  return (
    <section className="manifesto">
      <div className="manifesto-text">
        <p>
          Job search is noise.{" "}
          <span>
            Aggregators repost the same role ten times and leave listings up for weeks after they close.
          </span>
        </p>
        <p>
          tadpole reads the employer&rsquo;s board directly,{" "}
          <span>and your agent fills the forms. Nothing is sent until you approve it.</span>
        </p>
      </div>
    </section>
  );
}

function HowItWorks() {
  return (
    <section className="wrap section" id="how-it-works">
      <h2 className="section-title">Connect, search, approve.</h2>
      <div className="steps">
        <StepCard
          title="Connect"
          text="One command crawls 73 employers and adds tadpole to Claude Code, Claude Desktop, Cursor or Codex."
        >
          <CommandBlock command="tadpole init" />
          <ToolCallRow tool="crawl" result="21,876 jobs" time="73 boards" />
        </StepCard>
        <StepCard
          title="Search"
          text="Your agent filters by location, seniority, salary and date, then reads the posting."
        >
          <UserBubble>senior platform roles in Berlin, over €90k</UserBubble>
          <ToolCallRow tool="search_jobs" result="11 results" time="0.3s" />
        </StepCard>
        <StepCard
          title="Approve"
          text="Read each answer, then press send. It goes out in a Chrome window you can watch."
        >
          <div className="approve-snippet">
            <StatusChip status="waiting">Waiting</StatusChip>
            <Button tone="primary" size="sm" tabIndex={-1}>
              Approve and send
            </Button>
          </div>
        </StepCard>
      </div>
    </section>
  );
}

function StraightFromTheSource() {
  return (
    <section className="section-band">
      <div className="wrap source">
        <h2>
          Postings from{" "}
          <span className="inline-logos">
            {sources.map((source) => (
              <span key={source.name} className="inline-logo">
                <img src={source.logo} alt={source.name} width={24} height={24} />
              </span>
            ))}
          </span>{" "}
          employers&rsquo; own boards.
          <span className="tail"> Never LinkedIn or Indeed.</span>
        </h2>
        <p className="source-line">
          <strong>21,876 jobs</strong> from 73 employers on the first crawl, read straight from Greenhouse,
          Lever, Ashby and Workday &mdash; then recrawled around the clock.
        </p>
      </div>
    </section>
  );
}

function InControl() {
  return (
    <section className="wrap section control">
      <div>
        <h2 className="section-title">
          Your agent fills the form. <span className="muted">You press send.</span>
        </h2>
        <div className="trust-list">
          {trustRules.map((rule) => (
            <TrustItem key={rule.title} {...rule} />
          ))}
        </div>
      </div>
      <div className="control-card">
        <ApprovalCard
          logo="/logos/spotify.svg"
          title="Senior Backend Engineer, Ads Platform"
          company="Spotify"
          location="London"
          ats="Lever"
          fields={controlFields}
          attachment="cv-backend-2026.pdf"
        />
      </div>
    </section>
  );
}

function Agents() {
  return (
    <section className="wrap section agents" id="agents">
      <div>
        <h2 className="section-title">Any agent that speaks MCP.</h2>
        <p className="section-lead">
          <code className="inline-code">tadpole init</code> finds your agent and adds the server. Or add it by
          hand:
        </p>
        <div className="narrow">
          <CommandBlock command="tadpole mcp" />
        </div>
        <div className="tile-grid narrow-only">
          {agents.map((agent) => (
            <LogoTile key={agent.name} name={agent.name} logo={agent.logo} mark={agent.mark} />
          ))}
        </div>
      </div>
      <div className="tools">
        <div className="tools-head">MCP tools</div>
        <dl>
          {tools.map((tool) => (
            <Fragment key={tool.name}>
              <dt>{tool.name}</dt>
              <dd>{tool.text}</dd>
            </Fragment>
          ))}
        </dl>
      </div>
    </section>
  );
}

function PricingSection() {
  return (
    <section className="pricing" id="pricing">
      <div className="wrap section">
        <div className="intro" data-align="center">
          <h2>
            Free to run.<span className="tail"> Pay once for the feed.</span>
          </h2>
          <p className="lead">
            Everything that runs on your machine is open source. The feed is a one-off payment, and the price
            rises as seats sell.
          </p>
        </div>
        <Pricing />
      </div>
    </section>
  );
}

function Faq() {
  return (
    <section className="wrap section faq-section" id="faq">
      <h2 className="section-title">Questions people ask first.</h2>
      <dl className="faq">
        {faq.map((item) => (
          <div key={item.q}>
            <dt>{item.q}</dt>
            <dd>{item.a}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

function FinalCallToAction() {
  return (
    <section className="final-band">
      <div className="wrap final-cta">
        <Mascot state="searching" size="md" ripples={false} label="" />
        <h2>Start crawling.</h2>
        <p>One command, then ask your agent.</p>
        <CommandBlock command={installCommand} />
      </div>
    </section>
  );
}

export default function Home() {
  return (
    <>
      <Hero />
      <Manifesto />
      <HowItWorks />
      <StraightFromTheSource />
      <InControl />
      <Agents />
      <PricingSection />
      <Faq />
      <FinalCallToAction />
    </>
  );
}
