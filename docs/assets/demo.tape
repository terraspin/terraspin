# Terraspin landing demo (render from the repository root):
#   go build -o /tmp/ts ./cmd/terraspin && vhs docs/assets/demo.tape
# The recorded command is deterministic: --no-ai on a fixed fixture plan.
Set Shell "bash"
Set FontSize 20
Set Width 100
Set Height 32
Set Padding 20
Set Framerate 20
Set PlaybackSpeed 1
Set Theme "Tokyo Night"

Type "/tmp/ts --no-ai testdata/aws/sg_open_ssh_world/plan.json"
Enter
Sleep 1s
Show
Sleep 6s
