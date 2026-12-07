[CmdletBinding()]
param([Parameter(Mandatory)][ValidateSet('Add', 'Remove')][string]$Action)

$ErrorActionPreference = 'Stop'
$name = 'AI-Gateway-Caddy-TCP-8443'
$address = '192.168.1.86'
$port = '8443'
$rule = Get-NetFirewallRule -Name $name -PolicyStore PersistentStore -ErrorAction SilentlyContinue

if ($rule) {
    $ports = $rule | Get-NetFirewallPortFilter
    $addresses = $rule | Get-NetFirewallAddressFilter
    if (@($rule).Count -ne 1 -or $rule.Direction -ne 'Inbound' -or $rule.Action -ne 'Allow' -or
        $ports.Protocol -ne 'TCP' -or ($ports.LocalPort -join ',') -ne $port -or
        ($addresses.LocalAddress -join ',') -notin @($address, "$address/32") -or
        ($addresses.RemoteAddress -join ',') -ne 'Any') {
        throw "Existing rule '$name' does not match this deployment. No changes made."
    }
}

if ($Action -eq 'Remove') {
    if ($rule) { $rule | Remove-NetFirewallRule }
    return
}

if (!(Get-NetIPAddress -AddressFamily IPv4 -IPAddress $address -ErrorAction SilentlyContinue)) {
    throw "Address $address is not on this PC."
}
if ($rule) {
    if ($rule.Enabled -ne 'True' -or $rule.Profile -ne 'Any') {
        throw "Existing rule '$name' is not active for every profile. No changes made."
    }
    return
}

New-NetFirewallRule -Name $name -DisplayName 'AI Gateway Caddy probe (TCP 8443)' `
    -PolicyStore PersistentStore -Direction Inbound -Action Allow -Enabled True -Profile Any `
    -Protocol TCP -LocalAddress $address -LocalPort $port -RemoteAddress Any -EdgeTraversalPolicy Block |
    Out-Null
