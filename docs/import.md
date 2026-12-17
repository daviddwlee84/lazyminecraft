# Bring an existing world

Use a **copy** of a world you trust, and an empty, separate target. Import is not a Java ↔ Bedrock converter. It moves world data, not a server installation. Use the full offline snapshot workflow instead to move an entire managed deployment.

## Prepare a copy

- **Existing server:** stop it cleanly before copying, or use a completed save-coordinated world archive. On an SSH host, transfer that copy to the machine running the CLI first. Never copy a live LevelDB or running Java world. A folder path alone cannot prove the game stopped.
- **Java single player:** exit the game, then copy the whole save under `.minecraft/saves/`, including `level.dat`, `region/`, any `DIM-1`, `DIM1` or `dimensions/` and `playerdata/`. Do not merge split server dimensions or bring the launcher, mods or plugins. A save with dimensions stored in separate sibling worlds requires manual preparation.
- **Bedrock/iPad:** exit the world and close Minecraft. In Files, if available, look under **On My iPad → Minecraft → games → com.mojang → minecraftWorlds**. The folder names can be opaque: check `levelname.txt`. Copy the **entire folder** with `level.dat` and `db/`, compress the copy and transfer it to your computer. If the folder is unavailable, use [Minecraft's iPhone/iPad backup instructions](https://help.minecraft.net/hc/en-us/articles/40399876673421) with a Mac. An already exported `.mcworld` also works. Never move or delete the original.

Before copying, put valuables from your inventory and ender chest into an ordinary chest at known coordinates. Record spawn, player location, important buildings and any required packs or mods. The single-player owner may be stored under a different identity than a server account. No automatic player ID remapping is performed.

## Inspect, then import

```sh
lazyminecraft world inspect ./ipad-copy.zip
lazyminecraft world import family ./ipad-copy.zip --index 1 --dry-run
lazyminecraft world import family ./ipad-copy.zip --index 1 --yes
```

Inspect stages a temporary copy and lists candidate worlds. Check the path, name, edition, size, version hint, dimensions, Java player file count and warnings. `--index` is one-based and required for multiple worlds. Use an unchanged source between inspection and import. The dry run previews the operation; it does not replace inspection. Use a matching game version. The version check recognizes some numeric Java `Version.Name` and Bedrock `lastOpenedWithVersion` tags and rejects obvious downgrades. A missing hint, snapshot or custom version is **not** evidence of compatibility.

For a published GitHub Release, pass `gh:OWNER/REPO@TAG/ASSET.mcworld` or `gh:OWNER/REPO@TAG/ASSET.zip` as the source. This requires `gh` with read access. Use simple tag and asset names (letters, numbers, `_`, `.`, `+`, `-`), or download the files yourself. For Info-ZIP split archives, point to the final lowercase `.zip` with matching `.z01`, `.z02`, … beside it. Reassembly uses `zip -s 0`. Some Info-ZIP versions produce invalid output for individual files spanning several parts. If CRC validation fails, re-export as a single archive or copy the original stopped folder; **never bypass integrity checks**.

Allow temporary disk space for downloaded parts, private copies, the rejoined ZIP and extracted files. Intake limits the staged tree to 32 GiB, 200,000 entries and 40 nested separators. Links, traversal paths, ambiguous layouts, empty data directories, common scripts, nested packs and plugins are rejected. Review external dependencies separately; this is neither a malware scanner nor a full database validator. Import only trusted, self-contained worlds. Never point the tool at your home directory or a complete server root containing credentials.

## Verify before switching players

Test the copy first with a restricted allowlist. Check the server loaded the intended world (name, known locations, structures, seed where available), then log in and check the inventory, chest contents, dimensions, add-ons and expected player identity. A healthy server process alone cannot confirm this. On any discrepancy, stop the new copy, keep it isolated for inspection, and resume only the original. Do not play on both copies or overwrite the original with a partially upgraded world.
