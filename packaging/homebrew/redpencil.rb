# Homebrew formula for redpencil, rendered by packaging/homebrew/render.sh at
# each release and pushed to zupolgec/homebrew-tap as Formula/redpencil.rb.
# The @@...@@ placeholders are filled in from the release's SHA256SUMS.
class Redpencil < Formula
  desc "Helper for the redpencil Chrome extension: sends page comments to your coding agent"
  homepage "https://github.com/zupolgec/redpencil"
  version "@@VERSION@@"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/zupolgec/redpencil/releases/download/v@@VERSION@@/redpencil_darwin_arm64.tar.gz"
      sha256 "@@SHA256_darwin_arm64@@"
    end
    on_intel do
      url "https://github.com/zupolgec/redpencil/releases/download/v@@VERSION@@/redpencil_darwin_amd64.tar.gz"
      sha256 "@@SHA256_darwin_amd64@@"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/zupolgec/redpencil/releases/download/v@@VERSION@@/redpencil_linux_arm64.tar.gz"
      sha256 "@@SHA256_linux_arm64@@"
    end
    on_intel do
      url "https://github.com/zupolgec/redpencil/releases/download/v@@VERSION@@/redpencil_linux_amd64.tar.gz"
      sha256 "@@SHA256_linux_amd64@@"
    end
  end

  def install
    bin.install "redpencil"
  end

  def caveats
    <<~EOS
      Connect redpencil to your browsers (Chrome, Edge, Brave, Chromium, Vivaldi):
        redpencil install
      Run it again after installing a new browser. To disconnect: redpencil uninstall
    EOS
  end

  test do
    assert_equal version.to_s, shell_output("#{bin}/redpencil --version").strip
  end
end
