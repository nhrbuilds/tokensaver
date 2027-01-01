"""Build a Windows Installer package from the tested portable ZIP with msitools."""

import argparse
from pathlib import Path
import re
import shutil
import struct
import subprocess
import tempfile
import uuid
from xml.etree import ElementTree as ET
import zipfile

SOURCE = Path(__file__).resolve().parent
NAMESPACE = uuid.UUID("08cc35ea-e2d8-4b7f-90e7-b4c7c29e40d7")
XML = "{http://schemas.microsoft.com/wix/2006/wi}"
ET.register_namespace("", XML[1:-1])


def guid(name):
    return str(uuid.uuid5(NAMESPACE, name)).upper()


def payload(stage, archive, version):
    product = ET.parse(SOURCE / "product.wxs")
    root = product.find(XML + "Product")
    root.set("Id", guid("product/" + version))
    root.set("Version", version.split("-")[0])
    feature = root.find(XML + "Feature")
    required = {"tokensaver.exe", "LICENSE", "NOTICE.md", "THIRD_PARTY.txt",
                "THIRD_PARTY_NOTICES.md", "README.txt", "icon.png"}
    with zipfile.ZipFile(archive) as z:
        if not required.issubset(z.namelist()):
            raise ValueError("Incomplete portable package")
        for name in sorted(z.namelist()):
            if name == "licenses/":
                continue
            if name not in required and not re.fullmatch(r"licenses/[\w.-]+\.txt", name):
                raise ValueError(f"Unexpected portable file {name}")
            z.extract(name, stage)
            if name == "tokensaver.exe":
                continue
            parent = "Notices" if "/" in name else "INSTALLDIR"
            directory = root.find(f".//{XML}Directory[@Id='{parent}']")
            key = "Doc_" + guid(name).replace("-", "")
            component = ET.SubElement(directory, XML + "Component", Id=key, Guid=guid(name), Win64="yes")
            ET.SubElement(component, XML + "File", Id="F" + key, Source=name, KeyPath="yes")
            ET.SubElement(feature, XML + "ComponentRef", Id=key)
    png = (SOURCE.parents[1] / "ui/icon.png").read_bytes()
    w, h = struct.unpack_from(">II", png, 16)
    header = struct.pack("<HHHBBBBHHII", 0, 1, 1, w, h, 0, 0, 1, 32, len(png), 22)
    (stage / "app.ico").write_bytes(header + png)
    product.write(stage / "package.wxs", encoding="utf-8", xml_declaration=True)


def tables(stage):
    # wixl handles the files and cabinet. Import additional Windows Installer
    # tables directly to avoid bundling custom actions or a setup runtime.
    def export(name):
        text = subprocess.check_output(["msiinfo", "export", "app.msi", name], cwd=stage, text=True)
        return [line.split("\t") for line in text.splitlines()]

    def write(name, columns, types, keys, rows):
        lines = [columns.split(), types.split(), [name, *keys.split()], *rows]
        (stage / (name + ".idt")).write_bytes(
            "".join("\t".join(map(str, row)) + "\r\n" for row in lines).encode("ascii")
        )

    write("Environment", "Environment Name Value Component_", "s72 l64 L255 s72", "Environment",
          [["UserPath", "=-Path", "[~];[INSTALLDIR]", "App"]])
    # Read the 32-bit Evergreen runtime keys for both installation scopes.
    runtime = r"Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
    prefs = r"Software\nhrbuilds\TokenSaver"
    searches = [
        ["WEBVIEWUSER", 1, runtime, "pv", 2],
        ["WEBVIEWSYSTEM", 2, runtime, "pv", 2],
        ["DESKTOPSHORTCUT", 1, prefs, "DesktopShortcut", 18],
        ["STARTTRAY", 1, prefs, "StartTray", 18],
    ]
    write("RegLocator", "Signature_ Root Key Name Type", "s72 i2 s255 S255 I2", "Signature_", searches)
    write("AppSearch", "Property Signature_", "s72 s72", "Property Signature_",
          [[key, key] for key, *_ in searches])
    # MSI compares only three numeric fields. Replace preview builds of
    # the same numeric version instead of leaving two uninstall entries.
    upgrades = export("Upgrade")[3:]
    for row in upgrades:
        if row[-1] == "WIX_UPGRADE_DETECTED":
            row[4] = int(row[4]) | 512
    write("Upgrade", "UpgradeCode VersionMin VersionMax Language Attributes Remove ActionProperty",
          "s38 S20 S20 S255 i4 S255 s72", "UpgradeCode VersionMin VersionMax Language Attributes", upgrades)
    for table in ["InstallExecuteSequence", "InstallUISequence"]:
        sequence = export(table)[3:]
        sequence.append(["AppSearch", "", 50])
        if table == "InstallExecuteSequence":
            # Remove the prior version inside the transaction so a failed
            # upgrade can roll back before processing the new components.
            for row in sequence:
                if row[0] == "RemoveExistingProducts":
                    row[2] = 1501
            sequence.extend([["RemoveEnvironmentStrings", "", 3300], ["WriteEnvironmentStrings", "", 5200]])
        else:
            # Choose shortcut components before CostFinalize evaluates their conditions.
            sequence.append(["Setup", "NOT Installed AND UILevel = 5", 750])
            sequence.append(["Finish", "NOT Installed AND UILevel = 5", 1350])
        write(table, "Action Condition Sequence", "s72 S255 I2", "Action", sequence)

    write("Dialog", "Dialog HCentering VCentering Width Height Attributes Title Control_First Control_Default Control_Cancel",
          "s72 i2 i2 i2 i2 I4 L128 s50 S50 S50", "Dialog",
          [["Setup", 50, 50, 340, 180, 3, "TokenSaver Setup", "Desktop", "Install", "Cancel"],
           ["Finish", 50, 50, 340, 130, 3, "TokenSaver Setup", "Done", "Done", "Done"]])
    write("TextStyle", "TextStyle FaceName Size Color StyleBits", "s72 s32 i2 I4 I2", "TextStyle",
          [["Body", "Segoe UI", 9, "", 0], ["Heading", "Segoe UI", 12, "", 1]])
    controls = [
        ["Heading", "Text", 16, 12, 310, 22, 3, "", "{\\Heading}Install TokenSaver [ProductVersion]", "", ""],
        ["Info", "Text", 16, 39, 310, 40, 3, "", "{\\Body}Adds TokenSaver to your Start menu and PATH for this account. Quit the running tray before upgrading.", "", ""],
        ["Desktop", "CheckBox", 16, 82, 310, 16, 3, "DESKTOPSHORTCUT", "{\\Body}Create a desktop shortcut", "Startup", ""],
        ["Startup", "CheckBox", 16, 103, 310, 16, 3, "STARTTRAY", "{\\Body}Start the tray when I sign in", "Install", ""],
        ["Install", "PushButton", 172, 143, 72, 22, 3, "", "{\\Body}Install", "Cancel", ""],
        ["Cancel", "PushButton", 252, 143, 72, 22, 3, "", "{\\Body}Cancel", "Desktop", ""],
    ]
    finish = [
        ["Finish", "Title", "Text", 16, 12, 310, 22, 3, "", "{\\Heading}TokenSaver is installed", "", ""],
        ["Finish", "Next", "Text", 16, 40, 310, 44, 3, "",
         "{\\Body}Open TokenSaver from the Start menu to connect an agent. For the CLI, open a new terminal and run tokensaver version.", "", ""],
        ["Finish", "Done", "PushButton", 252, 93, 72, 22, 3, "", "{\\Body}Finish", "Done", ""],
    ]
    write("Control", "Dialog_ Control Type X Y Width Height Attributes Property Text Control_Next Help",
          "s72 s50 s20 i2 i2 i2 i2 i4 S50 L0 S50 L50", "Dialog_ Control",
          [["Setup", *row] for row in controls] + finish)
    write("CheckBox", "Property Value", "s72 L64", "Property", [["DESKTOPSHORTCUT", "1"], ["STARTTRAY", "1"]])
    write("ControlEvent", "Dialog_ Control_ Event Argument Condition Ordering",
          "s72 s50 s50 s255 S255 I2", "Dialog_ Control_ Event Argument Condition",
          [["Setup", "Install", "EndDialog", "Return", "1", 1], ["Setup", "Cancel", "EndDialog", "Exit", "1", 1],
           ["Finish", "Done", "EndDialog", "Return", "1", 1]])
    files = sorted(stage.glob("*.idt"))
    imports = [arg for path in files for arg in ("-i", path.name)]
    # Windows Installer indexes string keys by numeric string-pool ID.
    # The first import can reuse low IDs after higher ones have been assigned.
    # Reopen and import again with the populated pool to order existing keys.
    for _ in range(2):
        subprocess.run(["msibuild", "app.msi", *imports], cwd=stage, check=True)
    for path in files:
        expected = [line.split("\t") for line in path.read_text("ascii").splitlines()[3:]]
        if sorted(export(path.stem)[3:]) != sorted(expected):
            raise ValueError(f"MSI table changed during import: {path.stem}")
    conditions = [row[0] for row in export("LaunchCondition")[3:]]
    if not any("WIX_DOWNGRADE_DETECTED" in c for c in conditions) or not any(
        "WEBVIEWUSER" in c and "WEBVIEWSYSTEM" in c for c in conditions
    ):
        raise ValueError("MSI missing downgrade or WebView2 check")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("--test-upgrade", action="store_true", help="build a previous-version fixture outside dist")
    args = parser.parse_args()
    match = re.fullmatch(r"tokensaver-desktop_(\d+\.\d+\.\d+(?:-[\w.-]+)?)_windows_amd64.zip", args.archive.name)
    if not match:
        parser.error("Expected the versioned Windows desktop ZIP")
    version = "0.0.1" if args.test_upgrade else match[1]
    parts = [int(v) for v in version.split("-")[0].split(".")]
    if parts[0] > 255 or parts[1] > 255 or parts[2] > 65535:
        parser.error("Version outside Windows Installer range")
    out = Path("build/previous.msi") if args.test_upgrade else args.archive.with_suffix(".msi")
    out.parent.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=out.parent) as tmp:
        stage = Path(tmp)
        payload(stage, args.archive, version)
        subprocess.run(["wixl", "-a", "x64", "-o", "app.msi", "package.wxs"], cwd=stage, check=True)
        tables(stage)
        (stage / "app.msi").replace(out)
        if not args.test_upgrade:
            shutil.copyfile(stage / "tokensaver.exe", args.archive.with_suffix(".exe"))
    print(out)


if __name__ == "__main__":
    main()
