#!/bin/sh
# Makes the home folder that the pictures of the user guide show: a few
# folders of files with names worth renaming. Nothing of the machine's own
# files is in a picture.
#
#   sh website/shots/demo.sh FOLDER BRR
#
# FOLDER/home is made again from nothing. BRR is the command-line program,
# which writes the tags of the songs; what it keeps of that run goes to
# FOLDER/setup, apart from the state of the app that is shown.
set -eu
home=$1/home
brr=$2
export BRR_STATE_DIR="$1/setup"
root=$(cd "$(dirname "$0")/../.." && pwd)
data=$root/core/testdata

rm -rf "${home:?}" "${BRR_STATE_DIR:?}"
mkdir -p "$home/Desktop" "$home/Documents/Invoices" "$home/Downloads" "$home/Movies" \
  "$home/Music/Night Trains" "$home/Pictures/Lisbon" "$home/Pictures/Porto"

# file SOURCE TARGET SIZE STAMP: a copy that says it is SIZE bytes long and
# was changed at STAMP (YYYYMMDDhhmm). The length is a hole, not bytes on disk.
file() {
  cp "$1" "$2"
  dd if=/dev/zero of="$2" bs=1 count=0 seek="$3" 2>/dev/null
  touch -t "$4" "$2"
}

# Photos, as a phone names them.
n=0
for number in 4012 4013 4015 4016 4019 4020 4021 4024 4027 4028 4031 4033; do
  n=$((n + 1))
  file "$data/image/imageio-upright.jpg" "$home/Pictures/Lisbon/IMG_$number.JPG" \
    $((2100000 + n * 137000)) "202606$((11 + n / 3))$((10 + n))$((10 + n * 3))"
done
for number in 5101 5102 5104; do
  file "$data/image/imageio.heic" "$home/Pictures/Porto/IMG_$number.HEIC" 1850000 202606201130
done

# Songs: the tags are written from tidy names, then the names are made untidy.
album="$home/Music/Night Trains"
n=0
for title in "Last Platform" "Sleeper Car" "Blue Signal" "Midnight Freight" "Window Seat" "Branch Line" "Terminus" "First Light"; do
  n=$((n + 1))
  file "$data/audio/lame-plain.mp3" "$album/$n $title.mp3" $((5200000 + n * 410000)) 202603021$((n % 10))30
done
"$brr" --apply --in "$album" \
  --set-tag audio.title --match '^\d+ (.+)$' --text '$1' \
  --set-tag audio.track --match '^(\d+) ' --text '$1' \
  --set-tag audio.artist --text 'The Quiet Hours' \
  --set-tag audio.album --text '{parent}' \
  --set-tag audio.year --text 2024 \
  --regex '^(\d+) .*$' --with 'track$1' > /dev/null
# Writing the tags changed the files: each gets its date again.
n=0
for song in "$album"/track*.mp3; do
  n=$((n + 1))
  touch -t "202603021$((n % 10))30" "$song"
done

# Downloads, as they arrive.
for name in "Annual%20Report%20(final).pdf" "meeting_notes.v2.TXT" "budget   2026  draft.xlsx" \
  "holiday.jpg.JPG" "Résumé Zoë.docx" "IMG-20260614-WA0007.jpg"; do
  file "$data/document/quartz.pdf" "$home/Downloads/$name" 348000 202606141005
done

n=0
for name in "invoice 14-01-2026 northwind.pdf" "invoice 03-02-2026 northwind.pdf" "invoice 27-02-2026 lakeside.pdf" "invoice 09-03-2026 northwind.pdf"; do
  n=$((n + 1))
  file "$data/document/quartz.pdf" "$home/Documents/Invoices/$name" $((120000 + n * 9000)) "20260${n}151200"
done
