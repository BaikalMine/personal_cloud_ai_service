param(
    [Parameter(Mandatory)][string[]]$Path,
    [ValidateRange(1,5)][int]$Depth = 2,
    [ValidateRange(1,100)][int]$Top = 20,
    [string]$OutputPath
)
$ErrorActionPreference = 'Stop'
if (-not ('WorkspaceDiskAudit' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;

public sealed class DiskSizeGroup {
    public string Path { get; set; }
    public long Bytes { get; set; }
    public long Files { get; set; }
    public long CompressedFiles { get; set; }
}
public sealed class DiskSizeResult {
    public string Root { get; set; }
    public bool Exists { get; set; }
    public long Bytes { get; set; }
    public long Files { get; set; }
    public long Directories { get; set; }
    public long ReparsePointsSkipped { get; set; }
    public long UnreadableEntries { get; set; }
    public List<DiskSizeGroup> Groups { get; set; }
}
public static class WorkspaceDiskAudit {
    public static DiskSizeResult Measure(string root, int depth, int top) {
        root = System.IO.Path.GetFullPath(root);
        var result = new DiskSizeResult { Root = root, Exists = Directory.Exists(root), Groups = new List<DiskSizeGroup>() };
        if (!result.Exists) return result;
        var rootInfo = new DirectoryInfo(root);
        if ((rootInfo.Attributes & FileAttributes.ReparsePoint) != 0) {
            result.ReparsePointsSkipped++;
            return result;
        }
        var groups = new Dictionary<string, DiskSizeGroup>(StringComparer.OrdinalIgnoreCase);
        var pending = new Stack<DirectoryInfo>();
        pending.Push(rootInfo);
        while (pending.Count != 0) {
            var directory = pending.Pop();
            FileSystemInfo[] entries;
            try { entries = directory.GetFileSystemInfos(); result.Directories++; }
            catch (UnauthorizedAccessException) { result.UnreadableEntries++; continue; }
            catch (IOException) { result.UnreadableEntries++; continue; }
            foreach (var entry in entries) {
                try {
                    if ((entry.Attributes & FileAttributes.ReparsePoint) != 0) { result.ReparsePointsSkipped++; continue; }
                    if (entry is DirectoryInfo child) { pending.Push(child); continue; }
                    var file = (FileInfo)entry;
                    var bytes = file.Length;
                    var relative = System.IO.Path.GetRelativePath(root, directory.FullName);
                    var parts = relative.Split(System.IO.Path.DirectorySeparatorChar, System.IO.Path.AltDirectorySeparatorChar);
                    var key = string.Join(System.IO.Path.DirectorySeparatorChar.ToString(), parts.Take(depth));
                    DiskSizeGroup group;
                    if (!groups.TryGetValue(key, out group)) {
                        group = new DiskSizeGroup { Path = key };
                        groups.Add(key, group);
                    }
                    group.Bytes += bytes;
                    group.Files++;
                    if ((file.Attributes & FileAttributes.Compressed) != 0) group.CompressedFiles++;
                    result.Bytes += bytes;
                    result.Files++;
                } catch (UnauthorizedAccessException) { result.UnreadableEntries++; }
                  catch (IOException) { result.UnreadableEntries++; }
            }
        }
        result.Groups = groups.Values.OrderByDescending(x => x.Bytes).Take(top).ToList();
        return result;
    }
}
'@
}
$results = @(foreach ($root in $Path) {
    [WorkspaceDiskAudit]::Measure($root, $Depth, $Top)
})
$report = [pscustomobject]@{
    collectedAt = [DateTime]::UtcNow.ToString('o')
    method = 'Read-only metadata scan; reparse points skipped. Logical lengths are not physical allocation and can count hard links more than once.'
    roots = $results
}
$json = $report | ConvertTo-Json -Depth 8
if ($OutputPath) {
    $destination = [IO.Path]::GetFullPath($OutputPath)
    $workspace = [IO.Path]::GetFullPath((Split-Path $PSScriptRoot -Parent)).TrimEnd('\') + '\'
    if (!$destination.StartsWith($workspace, [StringComparison]::OrdinalIgnoreCase)) { throw 'Audit output must remain inside this repository.' }
    $null = New-Item -ItemType Directory -Path (Split-Path $destination -Parent) -Force
    [IO.File]::WriteAllText($destination, $json, [Text.UTF8Encoding]::new($false))
}
$json
