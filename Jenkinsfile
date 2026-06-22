// Jenkins declarative pipeline for FoodDash — the same flow as the GitHub Actions
// pipeline (.github/workflows), expressed for Jenkins:
//   compile/vet/test  →  validate manifests  →  build & push 5 images  →  deploy.
//
// Prerequisites on the Jenkins controller/agents:
//   - Docker available on the build agent (for image build/push).
//   - kubectl + kustomize on the agent (for the validate/deploy stages).
//   - Plugins: "Docker Pipeline", "Pipeline: Declarative", "Credentials Binding".
//   - Credentials (Manage Jenkins → Credentials):
//       * registry-creds : username/password for your container registry (GHCR/ECR/Docker Hub)
//       * kubeconfig      : "Secret file" credential holding a kubeconfig for the target cluster
//
// Override REGISTRY / IMAGE_REPO below (or via a Jenkins "String parameter") to
// point at your registry, e.g. REGISTRY=ghcr.io IMAGE_REPO=my-org/fooddash.

pipeline {
  agent any

  options {
    timestamps()
    disableConcurrentBuilds()
    buildDiscarder(logRotator(numToKeepStr: '20'))
    timeout(time: 40, unit: 'MINUTES')
  }

  environment {
    REGISTRY    = 'ghcr.io'
    IMAGE_REPO  = 'your-org/fooddash'      // <-- change to your registry path
    // Short commit SHA as the immutable image tag (falls back to the build number).
    IMAGE_TAG   = "${env.GIT_COMMIT ? env.GIT_COMMIT.take(7) : env.BUILD_NUMBER}"
  }

  stages {

    // 1) Compile, vet and test in a pinned Go toolchain container so the build
    //    is reproducible regardless of what's installed on the agent.
    stage('Build & Test (Go)') {
      agent {
        docker {
          image 'golang:1.25-alpine'
          reuseNode true                    // run in the workspace of the outer agent
          args '-v $HOME/go:/go'            // cache the module/build cache between runs
        }
      }
      steps {
        sh '''
          apk add --no-cache git build-base >/dev/null
          go build ./...
          go vet ./...
          go test ./... -count=1
        '''
      }
    }

    // 2) Make sure the Kubernetes manifests still render before we build anything.
    stage('Validate manifests') {
      steps {
        sh '''
          for overlay in dev prod; do
            echo "== rendering overlay: $overlay =="
            kubectl kustomize "deploy/k8s/overlays/$overlay" > /dev/null
          done
        '''
      }
    }

    // 3) Build one image per service and push it, tagged with the commit SHA and
    //    `latest`. The matrix runs the five services in parallel.
    stage('Build & Push images') {
      when { branch 'main' }
      matrix {
        axes {
          axis {
            name 'SERVICE'
            values 'api-gateway', 'user-service', 'restaurant-service', 'order-service', 'notification-service'
          }
        }
        stages {
          stage('docker build & push') {
            steps {
              script {
                // api-gateway's Dockerfile lives at the repo root path; the rest under services/.
                def dockerfile = (env.SERVICE == 'api-gateway')
                  ? 'api-gateway/Dockerfile'
                  : "services/${env.SERVICE}/Dockerfile"
                def image = "${REGISTRY}/${IMAGE_REPO}/${SERVICE}"

                withCredentials([usernamePassword(
                    credentialsId: 'registry-creds',
                    usernameVariable: 'REG_USER',
                    passwordVariable: 'REG_PASS')]) {
                  sh """
                    echo "\$REG_PASS" | docker login ${REGISTRY} -u "\$REG_USER" --password-stdin
                    docker build -f ${dockerfile} -t ${image}:${IMAGE_TAG} -t ${image}:latest .
                    docker push ${image}:${IMAGE_TAG}
                    docker push ${image}:latest
                    docker logout ${REGISTRY} || true
                  """
                }
              }
            }
          }
        }
      }
    }

    // 4) Pin the prod overlay to the freshly-built tags and apply. Gated to main
    //    and (optionally) a manual approval for production safety.
    stage('Deploy') {
      when { branch 'main' }
      steps {
        // Uncomment to require a human click before touching prod:
        // input message: 'Deploy to production?', ok: 'Deploy'
        withCredentials([file(credentialsId: 'kubeconfig', variable: 'KUBECONFIG')]) {
          dir('deploy/k8s/overlays/prod') {
            sh '''
              for svc in api-gateway user-service restaurant-service order-service notification-service; do
                kustomize edit set image fooddash/$svc=${REGISTRY}/${IMAGE_REPO}/$svc:${IMAGE_TAG}
              done
              kubectl apply -k .
              kubectl -n fooddash rollout status deploy/api-gateway --timeout=180s
            '''
          }
        }
      }
    }
  }

  post {
    success { echo "FoodDash pipeline OK — images tagged ${IMAGE_TAG}" }
    failure { echo 'FoodDash pipeline FAILED — check the stage logs above.' }
    always  { sh 'docker image prune -f >/dev/null 2>&1 || true' }  // tidy agent disk
  }
}
