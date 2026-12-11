import type { ReactNode } from "react";
import { Chip, DotSeparator, Icon, StatusChip } from "./ui";

export function UserBubble({ children }: { children: ReactNode }) {
  return (
    <div className="bubble">
      <p>{children}</p>
    </div>
  );
}

export function AgentText({ children }: { children: ReactNode }) {
  return <p className="agent-text">{children}</p>;
}

export function ToolCallRow({ tool, result, time }: { tool: string; result: string; time: string }) {
  return (
    <div className="tool-call">
      <Icon name="check" />
      <code>
        <span className="tool">{tool}</span>
        <span className="separator">·</span>
        <span>{result}</span>
      </code>
      <span className="time">{time}</span>
    </div>
  );
}

export type Posting = {
  logo: string;
  title: string;
  company: string;
  location: string;
  seniority: string;
  salary: string;
  posted: string;
  source: string;
};

export function JobCard({ job }: { job: Posting }) {
  return (
    <article className="job-card">
      <img className="logo-image" src={job.logo} alt="" width={36} height={36} />
      <div className="body">
        <div className="top">
          <h3>{job.title}</h3>
          <span className="posted">{job.posted}</span>
        </div>
        <div className="company">{job.company}</div>
        <div className="bottom">
          <span className="meta">
            <span>{job.location}</span>
            <DotSeparator />
            <span>{job.seniority}</span>
            <DotSeparator />
            <span className="salary">{job.salary}</span>
          </span>
          <Chip>{job.source}</Chip>
        </div>
      </div>
    </article>
  );
}

export type Field =
  | { kind: "filled"; label: string; source: string; answer: string }
  | { kind: "legal"; label: string };

export function FieldRow({ field }: { field: Field }) {
  return (
    <div className="field" data-kind={field.kind}>
      <div className="question">
        <span>{field.label}</span>
        {field.kind === "filled" && <span className="source">{field.source}</span>}
      </div>
      {field.kind === "filled" ? (
        <p className="answer">{field.answer}</p>
      ) : (
        <div className="legal">
          <span className="yours">Yours to answer</span>
        </div>
      )}
    </div>
  );
}

export function ApprovalCard({
  logo,
  title,
  company,
  location,
  ats,
  fields,
  attachment,
  attachmentNote = "CV · 142 KB",
}: {
  logo: string;
  title: string;
  company: string;
  location: string;
  ats: string;
  fields: Field[];
  attachment: string;
  attachmentNote?: string;
}) {
  return (
    <section className="approval" aria-label={`Application for ${title}`}>
      <header>
        <img className="logo-image" src={logo} alt="" width={40} height={40} />
        <div className="title">
          <h3>{title}</h3>
          <div className="meta">
            <span>{company}</span>
            <DotSeparator />
            <span>{location}</span>
            <DotSeparator />
            <span>via {ats}</span>
          </div>
        </div>
        <StatusChip status="waiting">Waiting for you</StatusChip>
      </header>
      <div>
        {fields.map((field) => (
          <FieldRow key={field.label} field={field} />
        ))}
      </div>
      <div className="attachment">
        <Icon name="file-text" />
        <code>{attachment}</code>
        <span>{attachmentNote}</span>
      </div>
    </section>
  );
}
