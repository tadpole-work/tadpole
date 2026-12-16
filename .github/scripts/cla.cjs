const SIGN_PHRASE = "I have read the CLA Document and I hereby sign the CLA";
const RECHECK = "recheck";
const ALLOWLIST = new Set(["wendoj", "dependabot[bot]", "github-actions[bot]"]);
const BRANCH = "cla-signatures";
const PATH = "signatures/v1/cla.json";
const STATUS = "cla";
const MARKER = "<!-- tadpole-cla -->";

async function readSignatures(github, repo) {
  try {
    const { data } = await github.rest.repos.getContent({ ...repo, path: PATH, ref: BRANCH });
    return { sha: data.sha, doc: JSON.parse(Buffer.from(data.content, "base64").toString("utf8")) };
  } catch (err) {
    if (err.status === 404) return { sha: undefined, doc: { signedContributors: [] } };
    throw err;
  }
}

async function writeSignatures(github, repo, sha, doc, login) {
  await github.rest.repos.createOrUpdateFileContents({
    ...repo,
    path: PATH,
    branch: BRANCH,
    sha,
    message: `chore: record CLA signature from @${login}`,
    content: Buffer.from(JSON.stringify(doc, null, 2) + "\n").toString("base64"),
  });
}

async function commitAuthors(github, repo, number) {
  const commits = await github.paginate(github.rest.pulls.listCommits, { ...repo, pull_number: number, per_page: 100 });
  const logins = new Map();
  const unlinked = [];
  for (const c of commits) {
    if (c.author && c.author.login) logins.set(c.author.login, c.author.id);
    else unlinked.push(c.sha.slice(0, 7));
  }
  return { logins, unlinked };
}

function commentBody(unsigned, unlinked, docUrl) {
  const lines = [MARKER];
  if (unsigned.length === 0 && unlinked.length === 0) {
    lines.push("All authors of this pull request have signed the [Contributor License Agreement](" + docUrl + "). Thank you.");
    return lines.join("\n");
  }
  lines.push("Thank you for your contribution. Before we can merge it, every author must sign the [Contributor License Agreement](" + docUrl + ").");
  if (unsigned.length > 0) {
    lines.push("", "To sign, read the agreement and post this comment on the pull request:", "", "```", SIGN_PHRASE, "```", "");
    lines.push("Not signed yet: " + unsigned.map((l) => "@" + l).join(", "));
  }
  if (unlinked.length > 0) {
    lines.push("", `These commits have an author email that is not linked to a GitHub account: ${unlinked.join(", ")}. Add the email to your GitHub account, or amend the commits, then comment \`${RECHECK}\`.`);
  }
  return lines.join("\n");
}

async function upsertComment(github, repo, number, body) {
  const comments = await github.paginate(github.rest.issues.listComments, { ...repo, issue_number: number, per_page: 100 });
  const existing = comments.find((c) => c.user && c.user.type === "Bot" && c.body && c.body.startsWith(MARKER));
  if (existing) {
    if (existing.body !== body) await github.rest.issues.updateComment({ ...repo, comment_id: existing.id, body });
  } else {
    await github.rest.issues.createComment({ ...repo, issue_number: number, body });
  }
}

module.exports = async ({ github, context, core }) => {
  const repo = { owner: context.repo.owner, repo: context.repo.repo };
  const payload = context.payload;

  let number;
  let comment;
  if (context.eventName === "pull_request_target") {
    number = payload.pull_request.number;
  } else if (context.eventName === "issue_comment") {
    if (!payload.issue.pull_request) return;
    comment = payload.comment;
    const text = comment.body.trim();
    if (text !== SIGN_PHRASE && text !== RECHECK) return;
    number = payload.issue.number;
  } else {
    return;
  }

  const { data: pr } = await github.rest.pulls.get({ ...repo, pull_number: number });
  if (pr.state !== "open") return;

  const { logins, unlinked } = await commitAuthors(github, repo, number);
  let { sha, doc } = await readSignatures(github, repo);
  const signed = new Set(doc.signedContributors.map((s) => s.id));

  if (comment && comment.body.trim() === SIGN_PHRASE) {
    const user = comment.user;
    if (logins.has(user.login) && !signed.has(user.id) && !ALLOWLIST.has(user.login)) {
      doc.signedContributors.push({
        name: user.login,
        id: user.id,
        comment_id: comment.id,
        created_at: comment.created_at,
        repoId: payload.repository.id,
        pullRequestNo: number,
      });
      await writeSignatures(github, repo, sha, doc, user.login);
      signed.add(user.id);
      core.info(`Recorded signature from ${user.login}.`);
    }
  }

  const unsigned = [...logins].filter(([login, id]) => !ALLOWLIST.has(login) && !signed.has(id)).map(([login]) => login);
  const ok = unsigned.length === 0 && unlinked.length === 0;

  await github.rest.repos.createCommitStatus({
    ...repo,
    sha: pr.head.sha,
    context: STATUS,
    state: ok ? "success" : "failure",
    description: ok ? "All authors have signed the CLA" : "The CLA is not signed by every author",
  });

  const needsComment = !ok || [...logins.keys()].some((l) => !ALLOWLIST.has(l));
  if (needsComment) {
    const docUrl = `${payload.repository.html_url}/blob/${payload.repository.default_branch}/CLA.md`;
    await upsertComment(github, repo, number, commentBody(unsigned, unlinked, docUrl));
  }
  core.info(ok ? "CLA check passed." : `CLA check failed. Unsigned: ${unsigned.join(", ") || "none"}. Unlinked commits: ${unlinked.join(", ") || "none"}.`);
};
