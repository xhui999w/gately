param(
    [Parameter(Mandatory)]
    [ValidatePattern('^v[0-9]+(\.[0-9]+){1,3}$')]
    [string] $Version,

    [string] $OutDir = 'dist/ipv6-proxy-lite'
)

$ErrorActionPreference = 'Stop'

function Invoke-Checked {
    $command = $args[0]
    $commandArgs = @($args | Select-Object -Skip 1)
    & $command @commandArgs
    if ($LASTEXITCODE -ne 0) {
        throw "$($args -join ' ') failed with exit code $LASTEXITCODE."
    }
}

Push-Location (Join-Path $PSScriptRoot '..')
try {
    if (Invoke-Checked git status --porcelain) {
        throw 'Run the update in a clean Gately Lite checkout.'
    }

    $upstreamTag = "refs/tags/upstream/$Version"
    Invoke-Checked git fetch --no-tags upstream "refs/tags/${Version}:$upstreamTag"
    Invoke-Checked git merge --no-edit $upstreamTag
    if ((Invoke-Checked git describe --tags --match 'upstream/v*' --abbrev=0 HEAD) -ne "upstream/$Version") {
        throw "The checkout already includes a newer upstream version than $Version."
    }
    $profile = Invoke-Checked go run ./tools/custombuild resolve -ipv6-proxy-lite | ConvertFrom-Json

    $previousLocales = $env:GATELY_LOCALES
    $env:GATELY_LOCALES = $profile.locales
    Push-Location web
    try {
        Invoke-Checked pnpm install --frozen-lockfile
        Invoke-Checked pnpm build
    } finally {
        Pop-Location
        $env:GATELY_LOCALES = $previousLocales
    }

    Invoke-Checked go test ./tools/custombuild ./internal/dnsprovider
    Invoke-Checked go test -tags $profile.tags -run '^TestProxyLiteModules$' ./internal/modules/registry/
    Invoke-Checked go run ./tools/custombuild build -ipv6-proxy-lite -skip-web -version $Version -targets 'linux-amd64,linux-arm64' -out $OutDir
} finally {
    Pop-Location
}
