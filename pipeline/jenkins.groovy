pipeline {
    agent any

    parameters {
        choice(name: 'OS', choices: ['linux', 'darwin', 'windows'], description: 'Pick OS')
        choice(name: 'ARCH', choices: ['amd64', 'arm64'], description: 'Pick ARCH')
        booleanParam(name: 'SKIP_TESTS', defaultValue: false, description: 'Skip tests')
    }

    environment {
        REPO = 'https://github.com/PerVenT/kbot'
        BRANCH = 'develop'
        REGISTRY = 'ghcr.io/pervent'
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
                script {
                    docker.withRegistry('https://ghcr.io', 'ghcr') {
                        sh "make push REGISTRY=${REGISTRY} PLATFORMS=${params.OS}/${params.ARCH}"
                    }
                }
            }
        }
    }
}
