package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// hostInfoScript reads the hardware of this computer, or of $env:AS_HOST through DCOM, because CIM
// goes through WinRM by default. It changes nothing on that computer.
const hostInfoScript = `[Console]::OutputEncoding = [Text.Encoding]::UTF8
$ErrorActionPreference = 'Stop'
try {
  $q = @{ OperationTimeoutSec = 20 }
  if ($env:AS_HOST) { $q.CimSession = New-CimSession -ComputerName $env:AS_HOST -SessionOption (New-CimSessionOption -Protocol Dcom) -OperationTimeoutSec 20 }
  $c = Get-CimInstance Win32_ComputerSystem @q
  $o = Get-CimInstance Win32_OperatingSystem @q
  $p = @(Get-CimInstance Win32_Processor @q)
  $d = @(Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' @q)
  ConvertTo-Json -Compress -Depth 3 -InputObject ([pscustomobject]@{
    name = $c.Name; model = ([string]$c.Manufacturer + ' ' + $c.Model).Trim()
    os = [string]$o.Caption; version = [string]$o.Version; boot = [DateTimeOffset]::new($o.LastBootUpTime).ToUnixTimeSeconds()
    cpu = ([string]$p[0].Name).Trim(); sockets = $p.Count
    cores = [int]($p | Measure-Object NumberOfCores -Sum).Sum; threads = [int]($p | Measure-Object NumberOfLogicalProcessors -Sum).Sum
    load = [int]($p | Measure-Object LoadPercentage -Average).Average
    ram = [int64]$o.TotalVisibleMemorySize * 1024; ram_free = [int64]$o.FreePhysicalMemory * 1024
    disks = @($d | ForEach-Object { [pscustomobject]@{ name = $_.DeviceID; label = [string]$_.VolumeName; size = [int64]$_.Size; free = [int64]$_.FreeSpace } })
  })
} catch { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }`

// HostInfo is the hardware of one computer; sizes are in bytes.
type HostInfo struct {
	Name    string     `json:"name"`
	Model   string     `json:"model"`
	OS      string     `json:"os"`
	Version string     `json:"version"`
	Boot    int64      `json:"boot"`
	CPU     string     `json:"cpu"`
	Sockets int        `json:"sockets"`
	Cores   int        `json:"cores"`
	Threads int        `json:"threads"`
	Load    int        `json:"load"` // percent, at the moment of reading
	RAM     int64      `json:"ram"`
	RAMFree int64      `json:"ram_free"`
	Disks   []HostDisk `json:"disks"`
	At      int64      `json:"at"` // when it was read
}

type HostDisk struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Size  int64  `json:"size"`
	Free  int64  `json:"free"`
}

// hostInfoHandler reads the hardware when asked; nothing polls it.
func hostInfoHandler(ls *taskLists) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := ls.pick(r.URL.Query().Get("host"))
		if l == nil {
			http.Error(w, "沒有這台主機", http.StatusNotFound)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var v HostInfo
		out, err := l.ps(ctx, hostInfoScript, "AS_HOST="+l.host)
		if err == nil {
			err = json.Unmarshal(out, &v)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		v.At = time.Now().Unix()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(v)
	}
}
