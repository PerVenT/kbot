pipeline {
    agent any

    parameters {
        choice(name: 'OS', choices: ['linux', 'darwin', 'windows'], description: 'Pick OS')
        choice(name: 'ARCH', choices: ['amd64', 'arm64'], description: 'Pick ARCH')
        booleanParam(name: 'SKIP_TESTS', defaultValue: false, description: 'Skip tests')
        string(name: 'REPO_URL', defaultValue: '', description: 'Порожньо = репо, з якого завантажено Jenkinsfile')
    }

    environment {
        REPO = "${params.REPO_URL ?: scm.userRemoteConfigs[0].url}"
        BRANCH = 'develop'
        REGISTRY = 'docker.io'
    }

    stages {
        stage("clone") {
            steps {
                echo 'CLONE REPOSITORY'
                git branch: "${BRANCH}", url: "${REPO}"
            }
        }

        stage("test") {
            when {
                expression { !params.SKIP_TESTS }
            }
            steps {
                echo 'TEST EXECUTION STARTED'
                sh 'make test'
            }
        }

        stage("build") {
            steps {
                echo 'BUILD EXECUTION STARTED'
                sh "make build BUILD_PLATFORMS=${params.OS}/${params.ARCH}"
            }
        }

        stage("image") {
            steps {
                script {
                    echo 'IMAGE BUILD EXECUTION STARTED'
                    sh "make image PLATFORMS=${params.OS}/${params.ARCH}"
                }
            }
        }

        stage("push") {
            steps {
                withCredentials([usernamePassword(
                    credentialsId: 'dockerhub',
                    usernameVariable: 'REG_USER',
                    passwordVariable: 'REG_PASS'
                )]) {
                    sh '''
                        set -euo pipefail
                        echo "$REG_PASS" | podman login "${REGISTRY}" -u "$REG_USER" --password-stdin
                        make push REGISTRY="${REGISTRY}/${REG_USER}" PLATFORMS="${OS}/${ARCH}"
                    '''
                }
            }
        }
    }
}
