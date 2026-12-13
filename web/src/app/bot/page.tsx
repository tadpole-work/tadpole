import type { Metadata } from "next";

export const metadata: Metadata = { title: "Crawler" };

export default function Bot() {
  return (
    <article className="prose">
      <h1 className="page-title">The tadpole crawler</h1>
      <p className="intro-text">
        Requests with the user agent <code>tadpole/&lt;version&gt; (+https://tadpole.work/bot)</code> come
        from tadpole, an open-source job crawler.
      </p>
      <ul>
        <li>It reads only public applicant tracking system APIs: Greenhouse, Lever, Ashby and Workday.</li>
        <li>It never crawls LinkedIn, Indeed or other job aggregators.</li>
        <li>It limits itself to a few requests per second per host and sends conditional requests.</li>
      </ul>
      <p>
        To ask for changes or report a problem, open an issue at{" "}
        <a href="https://github.com/tadpole-work/tadpole/issues">github.com/tadpole-work/tadpole/issues</a>.
      </p>
    </article>
  );
}
