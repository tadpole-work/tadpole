const quoted = (files) => files.map((file) => JSON.stringify(file)).join(" ");

export default {
  "*.go": (files) => [`gofmt -w ${quoted(files)}`, "go vet ./...", "go run ./tools/nocomments", "go run ./tools/passthrough"],
  "*.sql": () => "go run ./tools/nocomments",
};
