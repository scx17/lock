plugins {
    id("com.android.application")
}

android {
    namespace = "cn.quizlock.android"
    compileSdk = 37
    defaultConfig {
        applicationId = "cn.quizlock.android"
        minSdk = 30
        targetSdk = 37
        versionCode = providers.gradleProperty("quizlockVersionCode").orElse("9").get().toInt()
        versionName = providers.gradleProperty("quizlockVersionName").orElse("0.3.2-dev").get()
        testInstrumentationRunner = "cn.quizlock.android.SmokeInstrumentation"
    }
    buildFeatures { buildConfig = true }
    sourceSets.getByName("androidTest").assets.directories.add(rootProject.file("../../server/internal/starter").absolutePath)
    sourceSets.getByName("main").assets.directories.add("build/generated/native-licenses")
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    lint {
        warningsAsErrors = true
        // 构建版本固定，依赖升级提示不作为源码质量检查失败。
        disable += setOf("AndroidGradlePluginVersion", "GradleDependency")
    }
}

dependencies {
    implementation(files("libs/quizlock-core.aar"))
    implementation("androidx.activity:activity:1.13.0")
    implementation("androidx.core:core:1.18.0")
    testImplementation("junit:junit:4.13.2")
}
