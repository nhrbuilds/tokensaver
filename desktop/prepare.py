"""Prepare pinned browser assets for Go's embedded UI."""

from hashlib import sha256
from io import BytesIO
from pathlib import Path
import tarfile
from urllib.request import urlopen

DRIVER = {
    "driver.css": "9b47907a54c7629054ff09e5fbb7bcd139d672f69efd39df47862f337a3f9a9e",
    "driver.js.iife.js": "9ef0eb2b57694145f881c225e61c988df73c03da36f3b2b176de744c17cf1e0d",
}
CHART = {
    "chart.umd.js": "00b420295b61f4b3828c7fa0cce0498028597240923b3576d34242ae5a752fb4",
}


def prepare(library, version, folder, files):
    dest = Path(__file__).resolve().parent / "ui" / folder
    if all((dest / name).is_file() and sha256((dest / name).read_bytes()).hexdigest() == digest
           for name, digest in files.items()):
        return

    url = f"https://registry.npmjs.org/{library}/-/{library}-{version}.tgz"
    with urlopen(url, timeout=30) as response:
        archive = response.read(2_000_000)
    with tarfile.open(fileobj=BytesIO(archive), mode="r:gz") as package:
        assets = {}
        for name, digest in files.items():
            data = package.extractfile("package/dist/" + name).read(500_000)
            if sha256(data).hexdigest() != digest:
                raise SystemExit(f"Unexpected {library} content for {name}")
            assets[name] = data
    dest.mkdir(exist_ok=True)
    for name, data in assets.items():
        (dest / name).write_bytes(data)


if __name__ == "__main__":
    prepare("driver.js", "1.14.0", "driver", DRIVER)
    prepare("chart.js", "4.6.4", "chart", CHART)
