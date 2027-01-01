class Tokensaver < Formula
  desc "Condense coding-agent tool output locally through MCP tools or a shell hook"
  homepage "https://github.com/nhrbuilds/tokensaver"
  license "Apache-2.0"
  # Source builds use --HEAD until a stable source archive is published.
  head "https://github.com/nhrbuilds/tokensaver.git", branch: "main"

  depends_on "go" => :build

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w -X tokensaver/internal/version.Version=#{version}"), "./cmd/tokensaver"
  end

  def caveats
    <<~EOS
      TokenSaver's PreToolUse hook runs the bare command `tokensaver run …`, so
      tokensaver must stay on the agent's PATH. Then run:

        tokensaver init --agent claude   # or --agent codex
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/tokensaver version")
    # An unknown command exits 127 with a shell-style message.
    output = shell_output("#{bin}/tokensaver run definitely-not-a-command-xyz 2>&1; echo exit=$?", 0)
    assert_match "command not found", output
    assert_match "exit=127", output
  end
end
