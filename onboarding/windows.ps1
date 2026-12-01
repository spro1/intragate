#Requires -RunAsAdministrator
$ErrorActionPreference = 'Stop'

# 다시 실행해도 규칙이 중복되지 않게 기존 규칙을 지운다.
Get-DnsClientNrptRule | Where-Object { $_.Namespace -contains ".$Domain" } | Remove-DnsClientNrptRule -Force
Add-DnsClientNrptRule -Namespace ".$Domain" -NameServers $Dns1, $Dns2

$crt = Join-Path $env:TEMP 'private-apps-root.crt'
Set-Content -Path $crt -Value $RootCa -Encoding ascii
Import-Certificate -FilePath $crt -CertStoreLocation Cert:\LocalMachine\Root | Out-Null
Remove-Item $crt

Clear-DnsClientCache

try {
    Invoke-WebRequest "https://whoami.$Domain" -UseBasicParsing -TimeoutSec 10 | Out-Null
    "완료: https://whoami.$Domain 접속 확인"
} catch {
    Write-Error "설정은 끝났지만 접속 확인에 실패했습니다. VPN 연결과 브라우저의 보안 DNS(DoH) 설정을 확인하세요."
}
