# typed: false
# frozen_string_literal: true

# Generated from packaging/airs.rb in shogs/airs when a version is tagged.
# Edit it there, not in the tap.
class Airs < Formula
  desc "Read your Mac's markdown on your iPad or iPhone over Wi-Fi"
  homepage "https://github.com/shogs/airs"
  url "https://github.com/shogs/airs/archive/refs/tags/v@VERSION@.tar.gz"
  sha256 "@SHA256@"
  license "MIT"
  head "https://github.com/shogs/airs.git", branch: "main"

  depends_on "go" => :build
  depends_on :macos

  def install
    ENV["CGO_ENABLED"] = "1" # without cgo, airs send can't AirDrop
    ldflags = "-s -w -X airs/internal/version.Version=#{version}"
    system "go", "build", *std_go_args(ldflags:), "./cmd/airs"
  end

  service do
    run [opt_bin/"airs", "serve"]
    keep_alive successful_exit: false # after a crash, but not after airs stop
    process_type :background
    log_path var/"log/airs.log"
    error_log_path var/"log/airs.log"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/airs version")
  end
end
