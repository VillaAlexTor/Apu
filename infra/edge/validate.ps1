#Requires -Version 7.2
# Run only a freshly named, private Compose project. No existing APU volumes,
# endpoints, environment files, session credentials or published host ports.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$endpoint = docker context inspect --format '{{.Endpoints.docker.Host}}'
if ($LASTEXITCODE -ne 0 -or $endpoint -notmatch '^(npipe|unix)://' -or
    ($env:DOCKER_HOST -and $env:DOCKER_HOST -notmatch '^(npipe|unix)://')) {
    throw 'El ensayo requiere un motor Docker local.'
}
$project = 'apuedge-' + [guid]::NewGuid().ToString('N').Substring(0,12)
$compose = @('--project-name', $project, '--file', (Join-Path $PSScriptRoot 'lab.yaml'), '--profile', 'checks', '--progress', 'quiet')

function Invoke-ApuLabCompose {
    $output = docker compose @compose @args
    if ($LASTEXITCODE -ne 0) {
        $output | Where-Object { $_ -match 'FAIL|expected|lab_test.go:' } | Write-Host
        throw "Falló la operación de Compose en $project."
    }
    $output
}

function Invoke-ApuProbe([string]$Name) {
    $result = (Invoke-ApuLabCompose run --rm --no-deps -T probe '-test.run' "^TestLab$Name$") -join [Environment]::NewLine
    if ($result -notmatch "--- PASS: TestLab$Name ") {throw "Falta el resultado de $Name."}
    return $result
}

function Wait-ApuRoutes([ValidateSet('both','api-a','api-b','none')][string]$Expected) {
    $deadline = [DateTime]::UtcNow.AddSeconds(40)
    do {
        $state = Invoke-ApuLabCompose exec -T edge wget -T 2 -qO- http://127.0.0.1:8404/
        if ($state -eq $Expected) {return}
        Start-Sleep -Seconds 1
    } while ([DateTime]::UtcNow -lt $deadline)
    throw "HAProxy mantiene $state en vez de $Expected."
}

function Assert-ApuRoutes([string]$Expected) {
    Wait-ApuRoutes $Expected
    $result = Invoke-ApuProbe Healthy
    $ids = [regex]::Matches($result, 'route (req_[A-Z2-7]{26})')
    if ($ids.Count -ne 6) { throw 'Se esperaban seis solicitudes con correlación.' }
    $counts = @{}
    foreach ($service in @('api-a','api-b')) {
        $log = (Invoke-ApuLabCompose logs --no-log-prefix --no-color $service) -join ' '
        $counts[$service] = @($ids | Where-Object { $log.Contains($_.Groups[1].Value) }).Count
    }
    if (($counts['api-a'] + $counts['api-b']) -ne 6 -or
        ($Expected -eq 'both' -and ($counts['api-a'] -eq 0 -or $counts['api-b'] -eq 0)) -or
        ($Expected -ne 'both' -and $counts[$Expected] -ne 6)) {
        throw "Reparto inesperado para $Expected."
    }
    Write-Host "OK HTTPS, sesión, panel privado y WSS · api-a $($counts['api-a']) · api-b $($counts['api-b'])"
}

function Start-ApuReplica([ValidateSet('api-a','api-b')][string]$Service) {
    # Start just this container, without rerunning the disposable issuer.
    $id = Invoke-ApuLabCompose ps --all --quiet $Service
    if ($id -notmatch '^[0-9a-f]{12,64}$') { throw 'Contenedor de prueba desconocido.' }
    docker container start $id | Out-Null
    if ($LASTEXITCODE -ne 0) {throw "No se pudo iniciar $Service."}
    for ($n=0; $n -lt 35; $n++) {
        $health = docker inspect --format '{{.State.Health.Status}}' $id
        if ($health -eq 'healthy') {
            return
        }
        Start-Sleep -Seconds 1
    }
    throw "No se recuperó $Service."
}

function Stop-ApuReplica([ValidateSet('api-a','api-b')][string]$Service) {
    Invoke-ApuLabCompose stop --timeout 12 $Service
}

Write-Host "Laboratorio temporal $project"
Invoke-ApuLabCompose config --quiet
try {
    Invoke-ApuLabCompose build --quiet issuer migrate api-a api-b dashboard seed probe
    Invoke-ApuLabCompose up --detach --no-build --wait --wait-timeout 115 postgres edge dashboard api-a api-b
    $dbLog = (Invoke-ApuLabCompose logs --no-color postgres) -join ' '
    if ($dbLog -match 'duplicate key|already exists|ERROR:|PANIC:') {throw 'Se detectó un error al iniciar PostgreSQL.'}
    $check = "SELECT (SELECT count(*) FROM goose_db_version WHERE version_id=16 AND is_applied)=1 AND (SELECT count(*) FROM pg_stat_activity JOIN pg_stat_ssl USING(pid) WHERE application_name='apu-realtime' AND ssl)=2 AND NOT EXISTS (SELECT 1 FROM pg_stat_activity JOIN pg_stat_ssl USING(pid) WHERE usename='apu_app' AND NOT ssl)"
    $ready = Invoke-ApuLabCompose exec -T --user postgres postgres psql -XAt -U postgres -d apu_edge_lab -c $check
    if ($ready -ne 't') {throw 'No se acreditaron la migración, TLS y ambos receptores.'}
    Write-Host 'OK migraciones, TLS PostgreSQL y dos receptores'
    $init = Invoke-ApuLabCompose run --rm --no-deps -T seed '-test.run' '^TestLabSeed$'
    if ( ($init -join ' ') -notmatch '--- PASS: TestLabSeed ') {throw 'Falta la sesión sintética.'}
    Write-Host 'OK rol de API sin propiedad del esquema, edición de auditoría ni asignación de roles de plataforma'
    Assert-ApuRoutes both
    $null = Invoke-ApuProbe Boundary
    # A second client on the web network must still have a separate budget.
    # Otherwise a proxy that discards every address would also pass Boundary.
    $secondClient = @'
const origin = "https://apu.test:8443";
const res = await fetch(origin + "/api/v1/pairing/preview", {
    method: "POST", redirect: "error", signal: AbortSignal.timeout(9000),
    headers: {Origin: origin, "Content-Type": "application/json"}, body: "{}"
});
if (res.status !== 400) throw new Error("Second client HTTP " + res.status);
'@
    Invoke-ApuLabCompose exec -T dashboard node --input-type=module -e $secondClient
    Write-Host 'OK origen, rutas internas, límite compartido e independencia entre clientes'
    $flow = Invoke-ApuProbe Flow
    $socket = [regex]::Match($flow,'stream (req_[A-Z2-7]{26})').Groups[1].Value
    $change = [regex]::Match($flow,'change (req_[A-Z2-7]{26})').Groups[1].Value
    if (!$socket -or !$change) {throw 'No se pudo correlacionar el cambio con la conexión.'}
    $a = (Invoke-ApuLabCompose logs --no-log-prefix --no-color api-a) -join ' '
    $b = (Invoke-ApuLabCompose logs --no-log-prefix --no-color api-b) -join ' '
    if (!(($a.Contains($socket) -and $b.Contains($change)) -or ($b.Contains($socket) -and $a.Contains($change)))) {
        throw 'El aviso y la conexión deben provenir de servidores distintos.'
    }
    Write-Host 'OK cookies, CSRF, aviso WSS entre réplicas, revocación y cierre de sesión'
    Stop-ApuReplica api-a
    Assert-ApuRoutes api-b
    Start-ApuReplica api-a
    Wait-ApuRoutes both
    Stop-ApuReplica api-b
    Assert-ApuRoutes api-a
    Stop-ApuReplica api-a
    Wait-ApuRoutes none
    $null = Invoke-ApuProbe Unavailable
    Write-Host 'OK API sin réplicas devuelve 503 y el panel público sigue disponible'
    Start-ApuReplica api-a
    Start-ApuReplica api-b
    Assert-ApuRoutes both
    # The APIs stay live, but cannot enforce the shared attempt limit.
    # This targets only the disposable database created by this project.
    try {
        $null = Invoke-ApuLabCompose exec -T --user postgres postgres psql -X -v ON_ERROR_STOP=1 -U postgres -d apu_edge_lab -c 'REVOKE UPDATE ON attempt_windows FROM apu_app'
        Wait-ApuRoutes none
        foreach ($service in @('api-a','api-b')) {
            $null = Invoke-ApuLabCompose exec -T $service wget -qO- http://127.0.0.1:8080/healthz
        }
        $null = Invoke-ApuProbe Unavailable
        Write-Host 'OK retirada de réplicas vivas sin permiso para aplicar los límites'
    } finally {
        $null = Invoke-ApuLabCompose exec -T --user postgres postgres psql -X -v ON_ERROR_STOP=1 -U postgres -d apu_edge_lab -c 'GRANT UPDATE ON attempt_windows TO apu_app'
    }
    Wait-ApuRoutes both
    # A new privilege on a single audit column must also take both API
    # processes out of rotation, even while their connections are pooled.
    try {
        $null = Invoke-ApuLabCompose exec -T --user postgres postgres psql -X -v ON_ERROR_STOP=1 -U postgres -d apu_edge_lab -c 'GRANT UPDATE (action) ON audit_log TO apu_app'
        Wait-ApuRoutes none
        $null = Invoke-ApuProbe Unavailable
        Write-Host 'OK retirada de réplicas con permisos excesivos de auditoría'
    } finally {
        $null = Invoke-ApuLabCompose exec -T --user postgres postgres psql -X -v ON_ERROR_STOP=1 -U postgres -d apu_edge_lab -c 'REVOKE UPDATE (action) ON audit_log FROM apu_app'
    }
    Assert-ApuRoutes both
    Write-Host 'OK recuperación completa del laboratorio'
} finally {
    Invoke-ApuLabCompose down --volumes --rmi local --timeout 12
}
