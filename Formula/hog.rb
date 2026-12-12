class Hog < Formula
  desc "See what is using your Mac's memory, CPU, disk, energy and GPU"
  homepage "https://github.com/ericpollmann/hog"
  url "https://github.com/ericpollmann/hog/archive/refs/tags/v0.2.0.tar.gz"
  sha256 "63104d71855270316e5b77be5527f2538eaf271d4f01e3393d859e1e048f22f1"
  license "MIT"
  head "https://github.com/ericpollmann/hog.git", branch: "main"

  depends_on "go" => :build
  depends_on :macos

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w")
  end

  def caveats
    <<~EOS
      hog shows only your own processes. Run `sudo hog` for the full view, or see
      "Seeing everything" in the README for a permanent install.
    EOS
  end

  test do
    assert_match "Memory", shell_output("#{bin}/hog --print 3")
  end
end
